"""Batch returned media for a single director, then inspect the encoded deliverable."""
import hashlib
import json
from pathlib import Path
import subprocess

from studio import assets, bind, cache, compact, load, progress, save


def evidence(plan,a,b,offset,fps,budget):
    # Pi's original risk marks take priority over evenly spaced samples.
    risk=[round(t*fps/1000) for c in plan["cuts"] for t in c.get("riskMs",[])]
    for prev,shot in zip(plan["shots"],plan["shots"][1:]):
        if shot["target"] and (prev.get("occlusion") or not prev["target"]):
            risk.append(round(shot["fromMs"]*fps/1000))
    focus=sorted(set(t for t in risk if a<t<b-1))
    slots=max(0,budget-2)
    if len(focus)>slots:
        # Do not lose all later re-entries when a fast montage has many cuts.
        indices=[round((n+1)*(len(focus)+1)/(slots+1))-1 for n in range(slots)]
        focus=[focus[n] for n in indices]
    points=list(dict.fromkeys([b-1,a,*focus,(a+b-1)//2]))[:max(1,budget)]
    return [dict(sourceMs=round(t*1000/fps),takeMs=round((t-a+offset)*1000/fps)) for t in sorted(points)]


def inspect_returns(pi,plan,cuts,fps,issues,only,reuse_valid,continuation):
    from edit import select_window
    result=list(cuts)
    remaining=[]
    available_images=getattr(pi,"image_limit",None) or 16
    capacity=max(1,(available_images-1)//2)
    risk_budget=max(1,capacity-2)
    if reuse_valid:
        # Window selection is already locked. Spend the budget on adjacent
        # comparisons instead of reopening independent trimming sessions.
        risk_budget=max(1,capacity//2)
    multiple=sum(m["name"]!="source.mp4" and (not only or Path(m["name"]).stem==only)
                 for m,*_ in cuts)>1
    for pos,(m,a,b,nominal) in enumerate(cuts):
        key=Path(m["name"]).stem
        if key=="source" or (only and key!=only):
            continue
        available=round(m["durationMs"]*fps/1000)
        if available<b-a:
            raise ValueError("回片无足够画面，不能重复补帧")
        offset=min(nominal,available-b+a)
        result[pos]=(m,a,b,offset)
        # Reserve room for a neighbour where feasible. Keep any extra
        # space available for the actual link frame or a short flash.
        budget=risk_budget
        if multiple and not (continuation and pos==len(cuts)-1):
            budget=min(budget,max(1,capacity//2))
        pairs=evidence(plan,a,b,offset,fps,budget)
        pi.nodes[key]=m
        remaining.append(dict(key=key,pos=pos,a=a,b=b,offset=offset,available=available,pairs=pairs))
    if not remaining:
        return result
    bind(pi.nodes)
    while remaining:
        batch=[]
        left=capacity
        while remaining and left>=len(remaining[0]["pairs"]):
            if any(x["key"]==remaining[0]["key"] for x in batch):
                break
            entry=remaining.pop(0)
            left-=len(entry["pairs"])
            batch.append(entry)
        bykey={x["key"]:x["pairs"] for x in batch}
        first,*rest=bykey
        token=hashlib.sha256(compact(batch).encode()).hexdigest()[:16]
        progress("回看并剪辑",f"对照 {len(batch)} 段实际回片")
        notes=[dict(node=x["key"],sourceMs=[p["sourceMs"] for p in x["pairs"]],
                    takeMs=[p["takeMs"] for p in x["pairs"]],length=x["b"]-x["a"],
                    offsetFrames=x["offset"],maxOffset=x["available"]-x["b"]+x["a"]) for x in batch]
        focus=[t for c in plan["cuts"] for t in c.get("riskMs",[]) if any(
            item["a"]<=round(t*fps/1000)<item["b"] for item in batch)]
        note=f"""对照这批实际回片，时基 {fps}fps，length、offsetFrames、maxOffset 单位帧。{compact(notes)}
勘片时标出的重点原片毫秒：{compact(focus)}。可按需要在余量内追加观察。
用 canvas_inspect_image 查看 {pi.look} 一次。查看 source 的对应 sourceMs，以及各 node 在 takeMs 的清晰帧（按节点、按工具容量分次调用）。优先确认转身、遮挡和重新入镜时是否闪回原人物，必要时看相邻帧。只选一个连续区间，保持音画同取，不变速；轻微动作、背景或时间差异无需标注。
每个 node 分别调用 hypit_direct select，key 用 node，images=["{pi.look}"]，frames 含该 node 看到的 takeMs。选择 0..maxOffset 的 offsetFrames。剪不掉的明显问题填写 issue 和剪后段内起止毫秒。无依据不猜测。"""
        if continuation and not remaining:
            note+=f"\n下一组需要接续 {batch[-1]['key']}，请用 bridgeMs 指定实际取用内看过的可靠结束画面，说明其动作和空间；末尾有误或无法衔接则不传。"
        if reuse_valid:
            note+="\n已交付作品复查：不改原剪辑窗口。"
        try:
            reply=pi.ask("inspect-"+token,"edit",note,["source",*rest],source=first,coverage=dict(reviewGroup=bykey))
            ops={o["key"]:o for o in reply["ops"]}
            missing="没有返回可校验的剪辑决定"
        except (ValueError,KeyError,TypeError,RuntimeError) as err:
            ops={}
            missing=str(err)
        for item in batch:
            key,pos=item["key"],item["pos"]
            m,a,b,preferred=result[pos]
            try:
                op=ops.get(key)
                if not op or not op.get("originalVersions") or op.get("reviewPairs")!=bykey[key]:
                    raise ValueError(missing)
                if (any(v.get("sourceVersion")!=pi.nodes["source"]["version"] for v in op["originalVersions"])
                        or any(v.get("sourceVersion")!=m["version"] for v in op["versions"][:-1])
                        or op["versions"][-1]["viewVersion"]!=pi.nodes[pi.look]["version"]):
                    raise ValueError("剪辑使用的素材版本已改变")
                offset,issue=select_window(op,key,a,b,item["available"],fps)
                if reuse_valid and offset!=preferred:
                    raise ValueError("复查不能改变取用窗口")
                result[pos]=(m,a,b,offset)
                save(cache/("edit-"+key+".pi.json"),dict(run=reply["run"],ops=[op]))
                if issue:
                    issues.append(issue)
            except (ValueError,KeyError,TypeError,IndexError) as err:
                save(cache/("unreviewed-"+key+".json"),dict(reason=str(err)[:240]))
    return result


def audio_facts(path,fps,frames):
    raw=subprocess.check_output(["ffprobe","-v","error","-show_entries",
        "stream=codec_type,start_time,duration,nb_frames","-of","json",str(path)],timeout=25)
    streams={s["codec_type"]:s for s in json.loads(raw)["streams"]}
    video,audio=streams["video"],streams["audio"]
    drift=abs(float(video["duration"])-float(audio["duration"]))
    start=abs(float(video.get("start_time",0))-float(audio.get("start_time",0)))
    if int(video["nb_frames"])!=frames or max(start,drift)>1/fps+0.024:
        raise ValueError("成片帧数或音画起止时间与剪辑结果不符")
    return dict(frames=frames,startDeltaMs=round(start*1000),durationDeltaMs=round(drift*1000))


def visual_marks(answer,views,cuts,fps,issues,length):
    """Bind an actionable finding to the actual appearance Pi observed.
    Audio diagnostics and film-wide notes never become paid redo targets.
    """
    seen={v[field] for v in views if not v.get("videoOverview")
          for field in ("requestedMs","sampledMs") if type(v.get(field)) is int}
    marks=[]
    for finding in answer["visualIssues"]:
        lo,hi,at=(finding.get(k) for k in ("fromMs","untilMs","frameMs"))
        if (not all(type(t) is int for t in (lo,hi,at)) or not 0<=lo<=at<hi<=length
                or at not in seen or not str(finding.get("message","")).strip()):
            continue
        for m,a,b,_ in cuts:
            key=Path(m["name"]).stem
            x,y=round(a*1000/fps),round(b*1000/fps)
            if key=="source" or not x<=at<y or any(
                    i["segment"]==key and i["fromMs"]<y and i["untilMs"]>x for i in issues+marks):
                continue
            marks.append(dict(segment=key,segmentFromMs=x,segmentUntilMs=y,fromMs=max(x,lo),
                               untilMs=min(y,hi),message=finding["message"][:250]))
    return marks


def inspect_film(pi,film,cuts,fps,issues,measured):
    """Inspect the encoded output; a finding never invokes a media provider."""
    progress("检查成片")
    try:
        pi.nodes["film"]=film
        bind(pi.nodes)
        joins=[round(a*1000/fps) for _,a,_,_ in cuts if a]
        mode="经用户选择后回填参考音轨" if measured["originalAudioRestored"] else "沿用视频原生音轨"
        note=f"""请用 canvas_inspect_image 查看成片 film 的完整 videoOverview，结合统一图 {pi.look} 与原片 source，
重点查看实际重入和交接处的清晰帧。成片切点毫秒 {compact(joins)}。已有标记 {compact(issues)}。
优先检查原人物闪回、明显的背景跳变和动作断裂，轻微动作、背景或时间差异无需标注。只标记你从实际清晰帧核实的明显画面问题，写清具体时间和现象；没有则 visualIssues 为空。
音频方案为{mode}，属正常流程。音画起点差 {measured['startDeltaMs']} ms，时长差 {measured['durationDeltaMs']} ms，
参考视频近静音：{measured.get('sourceQuiet')}，成片近静音：{measured['quiet']}。仅在 summary 说明有依据的音画异常，不猜测听感，不将声音或流程状态标为画面问题。
只返回 JSON：{{"summary":"基于观察的结论","visualIssues":[{{"frameMs":已查看的成片清晰帧毫秒,"fromMs":成片毫秒,"untilMs":成片毫秒,"message":"明显画面问题"}}]}}。"""
        check=pi.ask("final-inspection","final",note,["source"],source="film")
        end=0
        views=[v for v in check["observations"] if v["nodeId"]=="film" and v.get("sourceVersion")==film["version"]]
        for lo,hi in sorted((v.get("fromMs",0),v["untilMs"]) for v in views if v.get("videoOverview")):
            if lo>end:
                break
            end=max(end,hi)
        if end<film["durationMs"] or not any("requestedMs" in v for v in views):
            raise ValueError("未完整观察编码成片")
        text=check["answer"]
        answer=json.loads(text[text.index("{"):text.rindex("}")+1])
        marks=visual_marks(answer,views,cuts,fps,issues,film["durationMs"])
        issues.extend(marks)
        save(cache/"final-check.json",dict(run=check["run"],version=film["version"],measured=measured,
                                          summary=answer.get("summary",""),issues=marks))
    except (KeyError,ValueError,TypeError,AttributeError,RuntimeError) as err:
        save(cache/"unreviewed-film.json",dict(reason=str(err)[:240],measured=measured))
