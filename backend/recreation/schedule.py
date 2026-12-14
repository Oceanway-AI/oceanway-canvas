"""Only Pi makes creative decisions. A single director consumes independent media receipts."""
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path
from queue import Queue, Empty
import subprocess

from capabilities import Limits
from edit import deliver, review
from produce import (accept_images, direct, image_orders, prepare_motions, timeline_label,
                     verify_appearance, video_order, view_instructions)
from studio import assets, bind, cache, load, media, progress, save, sha
import project


def shot_groups(plan):
    groups=[]
    for cut in plan["cuts"]:
        shots=[s for s in plan["shots"] if s["fromMs"]<cut["untilMs"] and s["untilMs"]>cut["fromMs"]]
        groups.append(dict(cut,shots=shots))
    return groups


def reused(cut,completed,fps):
    """A flashback uses a specific earlier selection, never a loop or an unedited person."""
    start,end,prev=[round(cut[k]*fps/1000) for k in ("fromMs","untilMs","reuseFromMs")]
    for selections in completed.values():
        for m,a,b,offset in selections:
            if a<=prev and prev+end-start<=b and m["name"]!="source.mp4":
                return (m,start,end,offset+prev-a)
    raise ValueError("闪回没有对应的已取用回片，不能重复补帧或混入原人物")


def movie_inputs(pi,cut,index,directions,catalogs,size,binding,bridge):
    fps=pi.fps
    source=pi.nodes["source"]
    limits=Limits.read(pi.spec,catalogs["video"])
    last=round(cut["fromMs"]*fps/1000)
    spans=[]
    for n,d in enumerate(directions):
        a,b=[round(d[k]*fps/1000) for k in ("fromMs","untilMs")]
        visible=any(s["target"] and s["fromMs"]<d["untilMs"] and s["untilMs"]>d["fromMs"] for s in pi.shots)
        if last!=a or b<=a or visible!=d["target"] or (visible and d["action"]=="keep"):
            raise ValueError("请核对取用范围和目标出镜，不能遗漏或保留原人物")
        last=b
        spans.append((None if d["action"]=="keep" else f"take{index}-{n}",a,b))
    if last!=round(cut["untilMs"]*fps/1000):
        raise ValueError("取用范围没有完整覆盖本组")
    motions=prepare_motions(source,directions,index,fps,size,limits)
    orders=[]
    ranges=[]
    for (key,a,b),d in zip(spans,directions,strict=True):
        offset=a
        if key:
            order,offset=video_order(pi,d,catalogs,size,key,fps,motions,bridge)
            orders.append(order)
        ranges.append((key,a,b,offset))
    verify_appearance(binding,orders)
    result=project.run(f"movies{index}",orders,catalogs) if orders else {}
    return [(result[key] if key else source,a,b,offset) for key,a,b,offset in ranges]


def boundary(pi,selection,issues):
    """Extract an observed frame from the actual trim, not the tail of the raw generation."""
    material,a,b,offset=selection
    key=Path(material["name"]).stem
    record=cache/("edit-"+key+".pi.json")
    if key=="source" or not record.exists():
        return None
    op=next((o for o in load(record)["ops"] if o["key"]==key),{})
    ms=op.get("bridgeMs")
    if type(ms) is not int or ms not in op.get("frames",[]) or op.get("offsetFrames")!=offset:
        return None
    i=round(ms*pi.fps/1000)
    absolute=round((a+i-offset)*1000/pi.fps)
    if not offset<=i<offset+b-a or any(x["fromMs"]<=absolute<x["untilMs"] for x in issues):
        return None
    if not any(v.get("nodeId")==key and v.get("sourceVersion")==material["version"]
               and ms in (v.get("requestedMs"),v.get("sampledMs")) for v in op["versions"]):
        return None
    if sha(assets/material["name"])!=material["sha256"]:
        raise ValueError("衔接回片版本不符")
    name=f"bridge-{key}-{i}"
    image=assets/(name+".png")
    # Decode the same frame clock used by Hypit, even when the upstream fps differs.
    temp=image.with_suffix(".part.png")
    subprocess.run(["ffmpeg","-nostdin","-v","error","-y","-i",str(assets/material["name"]),
                    "-vf",f"setpts=PTS-STARTPTS,fps={pi.fps},select=eq(n\\,{i})","-frames:v","1",str(temp)],check=True,timeout=90)
    if image.exists() and sha(image)!=sha(temp):
        raise ValueError("衔接帧与原回执不一致")
    temp.replace(image)
    ref=media(image.name)
    pi.nodes[name]=ref
    bind(pi.nodes)
    return save(cache/(name+".json"),dict(id=name,version=ref["version"],end=b,fromTake=key,
                sourceSha=material["sha256"],selected=[offset,offset+b-a],frame=i,sha256=ref["sha256"],note=op["evidence"]))


def run_ready(pi,plan,catalogs,size,binding,limit):
    groups=shot_groups(plan)
    pi.image_limit=limit
    camera_queue=Queue()
    pending={}
    completed={}
    locked=set()
    issues=[]
    needs={}
    requested={}
    for i,g in enumerate(groups,1):
        has_target=any(s["target"] for s in g["shots"])
        needs[i]=list(dict.fromkeys(g.get("cameraMs",[]))) if has_target and "reuseFromMs" not in g else []
        for ms in needs[i]:
            requested.setdefault(ms,i)
    # Use one Pi session at a time. Image and movie builds share the existing
    # Hypit endpoint pool; neither is blocked on unrelated producer receipts.
    def paint(tag,items):
        orders=image_orders(pi,tag,items,catalogs,size)
        mapping={o["id"]:(d,o) for o,d in zip(orders,items,strict=True)}
        def accepted(k,m):
            camera_queue.put((tag,*mapping[k],m))
        project.run(tag,orders,catalogs,on_result=accepted)

    def accept_entry(entry):
        tag,d,o,m=entry
        camera,=accept_images(pi,tag,[d],[o],{o["id"]:m})
        pi.cameras[camera["ms"]]=camera

    def select_previous(i):
        if i not in locked:
            link=(i<len(groups) and groups[i].get("continues") and "reuseFromMs" not in groups[i]
                  and completed[i][-1][0]["name"]!="source.mp4")
            completed[i]=review(pi,plan,completed[i],pi.fps,issues,continuation=bool(link))
            locked.add(i)
        return completed[i][-1]

    def drain():
        while not camera_queue.empty():
            accept_entry(camera_queue.get_nowait())
        for idx,job in list(pending.items()):
            if job.done():
                completed[idx]=job.result()
                del pending[idx]

    def direct_one():
        drain()
        for i,group in enumerate(groups,1):
            if i in pending or i in completed:
                continue
            if "reuseFromMs" in group:
                supplier=next((j for j,g in enumerate(groups,1)
                               if g["fromMs"]<=group["reuseFromMs"]<g["untilMs"]),None)
                if supplier not in completed:
                    continue
                select_previous(supplier)
                selection=reused(group,completed,pi.fps)
                completed[i]=[selection]
                # A known defect in the reused interval occurs again at a
                # different timeline position, with its own redo target.
                old=group["reuseFromMs"]
                delta=group["fromMs"]-old
                for mark in list(issues):
                    left=max(old,mark["fromMs"])
                    right=min(group["untilMs"]-delta,mark["untilMs"])
                    if left<right and mark["segment"]==Path(selection[0]["name"]).stem:
                        issues.append(dict(mark,fromMs=left+delta,untilMs=right+delta,
                                           segmentFromMs=group["fromMs"],segmentUntilMs=group["untilMs"]))
                locked.add(i)
                return True
            if any(ms not in pi.cameras for ms in needs[i]):
                continue
            if not needs[i] and any(s["target"] for s in group["shots"]):
                continue
            link=None
            if i>1 and group.get("continues"):
                if i-1 not in completed:
                    continue
                link=boundary(pi,select_previous(i-1),issues)
            choices=[pi.cameras[ms] for ms in needs[i]]
            ops=direct(pi,i,[group],catalogs,size,reuse_only=True,bridge=link,available=choices)
            if all(d["action"]=="keep" for d in ops):
                completed[i]=movie_inputs(pi,group,i,ops,catalogs,size,binding,link)
                progress("保留原片片段",timeline_label(group["fromMs"],group["untilMs"]))
            else:
                progress("准备并生成视频",timeline_label(group["fromMs"],group["untilMs"]))
                pending[i]=videos.submit(movie_inputs,pi,group,i,ops,catalogs,size,binding,link)
            return True
        return False

    image_jobs=[]
    with ThreadPoolExecutor(max_workers=2) as painters, ThreadPoolExecutor(max_workers=4) as videos:
        # Keep camera plan batching independent of the order of the shots.
        remaining=list(requested)
        planned=[]
        batch=0
        while remaining:
            batch+=1
            progress("准备各视角的参考图")
            times=remaining[:max(1,limit-1)]
            del remaining[:len(times)]
            subset=[groups[i-1] for i in dict.fromkeys(requested[t] for t in times)]
            result=view_instructions(pi,batch,subset,planned=planned,requested=times)
            by_time={d["frames"][0]:d for d in result["ops"]}
            missing=[t for t in times if t not in by_time]
            # A partially accepted tool turn is not an image rejection.
            # Finish only the omitted instructions before the first image order.
            if missing and not (cache/f"v{batch}.orders.json").exists():
                extra=view_instructions(pi,f"{batch}-pending",subset,planned=planned,requested=missing)
                by_time.update({d["frames"][0]:d for d in extra["ops"] if d["frames"][0] in missing})
            elif missing and (cache/f"views-v17-{batch}-pending.pi.json").exists():
                extra=load(cache/f"views-v17-{batch}-pending.pi.json")
                by_time.update({d["frames"][0]:d for d in extra["ops"] if d["frames"][0] in missing})
            if set(times)!=set(by_time):
                raise ValueError("代表帧与 Pi 规划的素材映射不符，未重复制图")
            planned.extend(dict(ms=t,note=by_time[t]["evidence"]) for t in times)
            image_jobs.append(painters.submit(paint,"v"+str(batch),[by_time[t] for t in times]))
            while direct_one():
                pass
        for i,group in enumerate(groups,1):
            if needs[i] or "reuseFromMs" in group or not any(s["target"] for s in group["shots"]):
                continue
            batch+=1
            result=view_instructions(pi,batch,[group],planned=planned)
            extra={d["frames"][0]:d for d in result["ops"]}
            needs[i]=list(extra) or list(requested)
            if not needs[i]:
                raise ValueError("Pi 未选出本组所需的机位")
            fresh=[d for ms,d in extra.items() if ms not in requested]
            if fresh:
                for d in fresh:
                    requested[d["frames"][0]]=i
                    planned.append(dict(ms=d["frames"][0],note=d["evidence"]))
                image_jobs.append(painters.submit(paint,"v"+str(batch),fresh))
        while len(completed)<len(groups):
            if direct_one():
                continue
            if not pending and all(j.done() for j in image_jobs) and camera_queue.empty():
                for job in image_jobs:
                    job.result()
                if len(completed)!=len(groups):
                    raise ValueError("制作依赖尚未满足")
                break
            try:
                accept_entry(camera_queue.get(timeout=1))
            except Empty:
                pass
        for job in image_jobs:
            job.result()
    unreviewed=[s for i in sorted(completed) if i not in locked for s in completed[i]]
    selected=iter(review(pi,plan,unreviewed,pi.fps,issues))
    cuts=[s if i in locked else next(selected) for i in sorted(completed) for s in completed[i]]
    if not cuts or cuts[0][1]!=0 or cuts[-1][2]!=round(pi.nodes["source"]["durationMs"]*pi.fps/1000) or any(
            left[2]!=right[1] for left,right in zip(cuts,cuts[1:])):
        raise ValueError("成片时间线不完整")
    deliver(pi.nodes["source"],cuts,size,pi.fps,issues,pi=pi)
