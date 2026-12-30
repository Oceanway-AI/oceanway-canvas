"""Project preparation from recorded Pi decisions. No model calls outside Studio."""
from fractions import Fraction
import re
import subprocess

from PIL import Image
from capabilities import Limits, variant
import project
from edit import deliver, review
from studio import assets, bind, cache, compact, input_versions, load, media, probe, progress, rpc, save, sha, upload_group

SIZES={"16:9":(1280,720),"9:16":(720,1280),"1:1":(1024,1024)}

WHITE_POLICY="generated-white-v1"


def pin_appearance(identity,look):
    """Keep a single generated identity across the whole work and restarts."""
    manifest=cache/"appearance.json"
    record={role:{k:m[k] for k in ("resourceId","sha256","version")}
            for role,m in (("identity",identity),("look",look))}
    record["policy"]=WHITE_POLICY
    if manifest.exists():
        if load(manifest)!=record:
            raise ValueError("当前统一造型与本作品已采用的版本不符，请从原作品恢复")
    else:
        save(manifest,record)
    return record


def verify_appearance(binding, orders):
    for item in orders:
        images=[ref for ref in item["refs"] if ref["role"]=="image"]
        if not images:
            continue
        if len(images)<2 or any(images[0].get(k)!=v for k,v in binding["look"].items()):
            raise ValueError("镜头未使用本片统一造型")
        if sha(assets/images[0]["name"])!=binding["look"]["sha256"]:
            raise ValueError("统一造型原件已变化")


def ffmpeg(src,out,*args):
    subprocess.run(["ffmpeg","-nostdin","-y","-v","error","-i",str(src),*args,str(out)],
                   timeout=180,stdout=subprocess.DEVNULL,check=True)


def frame_file(src, ms, name):
    path=assets/(name+".png")
    if not path.exists():
        vf=f"setpts=PTS-STARTPTS,select='between(round(t*1000),{max(ms-1000,0)},{ms})'"
        ffmpeg(assets/src["name"],path,"-vf",vf,"-fps_mode","passthrough","-threads","1","-update","1","-an")
    return path.name


def clip_file(src,a,b,fps,size,name):
    total=round(src["durationMs"]*fps/1000)
    if a==0 and b==total and (src["width"],src["height"])==size:
        return src["name"]
    w,h=size
    path=assets/(name+".mp4")
    stamp=cache/(name+".window.json")
    window=dict(source=src["sha256"],start=a,end=b,fps=fps,width=w,height=h,audio=src["audio"])
    saved=load(stamp) if stamp.exists() else None
    if saved and saved["window"]!=window:
        raise ValueError("已缓存的参考视频属于不同原片或时段，不能替换原任务输入")
    if not saved or not path.exists():
        # An interrupted encode or an older job may have a file but no
        # window receipt. Recreate locally; never overwrite a paid reference.
        staged=path.with_suffix(".part.mp4")
        vf=(f"setpts=PTS-STARTPTS,fps={fps},trim=start_frame={a}:end_frame={b},setpts=PTS-STARTPTS,"
            f"scale={w}:{h}:force_original_aspect_ratio=decrease,pad={w}:{h}:(ow-iw)/2:(oh-ih)/2,setsar=1")
        sound=["-an"]
        if src["audio"]:
            af=f"aresample=48000,atrim=start_sample={round(a*48000/fps)}:end_sample={round(b*48000/fps)},asetpts=PTS-STARTPTS"
            sound=["-af",af,"-c:a","aac","-b:a","192k"]
        ffmpeg(assets/src["name"],staged,"-vf",vf,"-c:v","libx264","-preset","veryfast","-crf","16",
               "-pix_fmt","yuv420p","-threads","4",*sound,"-movflags","+faststart")
        digest=sha(staged)
        if (saved and saved["sha256"]!=digest) or (path.exists() and sha(path)!=digest):
            staged.unlink()
            raise ValueError("已采用的参考片段与本次取帧结果不同，请核对原始时间段")
        staged.replace(path)
        save(stamp,dict(window=window,sha256=digest))
    elif sha(path)!=saved["sha256"]:
        raise ValueError("参考视频文件与保存的区间回执不同")
    meta=probe(path)
    if meta["count"]!=b-a or src["audio"]!=meta["audio"]:
        raise ValueError("参考片段帧数或音轨不符")
    return path.name


def clip(src,a,b,fps,size,name):
    file=clip_file(src,a,b,fps,size,name)
    return src if file==src["name"] else media(file)


def model(catalog):
    name=catalog["model_name"]
    return dict(channelId="oceanway-platform",channelModelKey=name,nativeVariantId=variant(catalog)["id"])


def order(d,kind,refs,params,catalogs):
    if not re.fullmatch("[a-z][a-z0-9-]{0,47}",d["key"]):
        raise ValueError("Invalid key")
    prompt="\n".join(x for x in (d["prompt"],d.get("continuity")) if x)
    return dict(id=d["key"],kind=kind,run=d["run"],model=model(catalogs[kind]),params=params,prompt=prompt,refs=refs)


def image_orders(pi,tag,items,catalogs,size):
    prefix="im-"+tag+"-"
    params={**variant(catalogs["image"])["defaults"],"/size":"%dx%d"%size}
    orders=[]
    for d in items:
        if tag!="look" and (d["action"]!="view" or d["images"]!=[pi.look]):
            raise ValueError("机位编辑须使用对应原帧和本片统一图")
        original,*images=d["versions"]
        if (original["nodeId"]!="source" or original["sourceVersion"]!=pi.nodes["source"]["version"]
                or d["frames"][0] not in (original.get("requestedMs"),original.get("sampledMs"))
                or [(v["nodeId"],v["viewVersion"]) for v in images]!=[(k,pi.nodes[k]["version"]) for k in d["images"]]):
            raise ValueError("制图依据与当前原片或参考图版本不一致")
    originals=upload_group([frame_file(pi.nodes["source"],d["frames"][0],f"frame-{d['frames'][0]}") for d in items])
    for d,orig in zip(items,originals,strict=True):
        refs=[orig]+[pi.nodes[node] for node in d["images"]]
        orders.append(order(dict(d,key=prefix+d["key"][:48-len(prefix)]),"image",refs,params,catalogs))
    if len({o["id"] for o in orders})!=len(orders):
        raise ValueError("机位短名重复")
    return orders


def prepare_images(pi,tag,items,catalogs,size):
    orders=image_orders(pi,tag,items,catalogs,size)
    generated=project.run(tag,orders,catalogs)
    return accept_images(pi,tag,items,orders,generated)


def accept_images(pi,tag,items,orders,generated):
    """Use the actual edit receipts. The generated file is also the video reference."""
    result=[]
    for d,o in zip(items,orders,strict=True):
        key=o["id"]
        img=generated.get(key)
        if (not img or img.get("role")!="image" or not img.get("resourceId") or not img.get("version")
                or img.get("name")!=key+".png" or not (assets/img["name"]).is_file()
                or sha(assets/img["name"])!=img.get("sha256")):
            raise ValueError("缺少可用的图片生成原件或与任务回执不一致："+key)
        with Image.open(assets/img["name"]) as image:
            image.verify()
        # A previous build may already have bound the job ID to different
        # pixels on the private canvas. Never overwrite that binding.
        node=key if tag=="look" else "scene-"+key
        pi.nodes[node]=img
        result.append(dict(id=node,ms=d["frames"][0],note=d["evidence"],version=img["version"]))
    bind(pi.nodes)
    return result


def windows(plan,image_limit):
    # Batch visual observations, never split a take to satisfy context limits.
    # Reserve one slot for the shared look. The final prompt uses no image budget.
    group=[]
    cost=0
    for cut in plan["cuts"]:
        shots=[s for s in plan["shots"] if s["fromMs"]<cut["untilMs"] and s["untilMs"]>cut["fromMs"]]
        needed=sum(s["target"] for s in shots)
        if group and (cost+needed+1>image_limit or cut.get("continues")):
            yield group
            group=[]
            cost=0
        group.append(dict(**cut,shots=shots))
        cost+=needed
    if group:
        yield group


def timeline_label(start_ms,end_ms):
    def seconds(ms):
        return f"{ms / 1000:.3f}".rstrip("0").rstrip(".")
    return f"原片 {seconds(start_ms)}–{seconds(end_ms)} 秒"


def view_instructions(pi,index,group,start_only=False,planned=(),requested=None):
    if not any(s["target"] for cut in group for s in cut["shots"]):
        return None
    # A pre-upgrade group is useful only if its original edits were ordered.
    # Never resume an old inspection conversation to design new images.
    if (cache/f"v{index}.orders.json").exists() and (cache/f"views{index}.pi.json").exists():
        if not all(o["prompt"].lstrip().startswith("以 @image1 为唯一编辑底图")
                   for o in load(cache/f"v{index}.orders.json")):
            raise ValueError("旧任务没有可确认的带景编辑原件，已保留原任务，请新建作品")
        return load(cache/f"views{index}.pi.json")
    existing=list(pi.cameras.values())+list(planned)
    requested_note="" if requested is None else f"按你勘片时为这些制作组指定的代表帧，只处理 {compact(requested)} 毫秒，每个点各一条 view，同一时间只做一次。"
    return pi.ask(f"views-v17-{index}","views",f"""勘片与切分：{compact(group)}。全片统一白底图 {pi.look}。本片已有或已安排的代表帧：{compact(existing)}。
优先复用同机位或相似视角。全部可复用时直接说明，无需写制图指令。仅为缺少的代表视角制图，不按每个手势或舞步制图。
先用 canvas_inspect_image 看统一图和选定时刻的 source 清晰原帧。再并列调用 hypit_direct 的 view，每条 frames 只填该原帧时间，images 只传统一图。evidence 记录机位、动作和遮挡，供后续选图。
提示写明以 @image1 原帧为编辑底图，按 @image2 统一造型只换指定目标，保留原场景、构图、画幅、位置比例、姿态、遮挡、持物和配角。局部出画不补全。此阶段只做带景机位，不写视频提示。{requested_note}""",start_only=start_only)


def direct(pi,index,group,catalogs,size,following=None,reuse_only=False,bridge=None,available=None):
    limits=Limits.read(pi.spec,catalogs["video"])
    shots=[{k:s[k] for k in ("fromMs","untilMs","target","occlusion") if k in s} for s in pi.shots]
    coverage=dict(shots=shots,minReferenceMs=limits.min_ref,maxReferenceMs=limits.max_ref,
                  sourceDurationMs=pi.nodes["source"]["durationMs"],fps=pi.fps)
    result=None if reuse_only else view_instructions(pi,index,group)
    if result is not None:
        # A representative frame is edited once per locked look. Do not
        # schedule a second job when a neighbouring group reuses this view.
        pending={}
        for d in result["ops"]:
            ms=d["frames"][0]
            if ms not in pi.cameras:
                pending.setdefault(ms,d)
        if pending:
            tag=f"v{index}"
            if following and not (cache/(tag+".complete.json")).exists():
                planned=[dict(ms=t,note=d["evidence"]) for t,d in pending.items()]
                view_instructions(pi,index+1,following,start_only=True,planned=planned)
            for c in prepare_images(pi,tag,list(pending.values()),catalogs,size):
                pi.cameras[c["ms"]]=c
            if following and (cache/f"views-v17-{index+1}.agent.json").exists():
                view_instructions(pi,index+1,following)
        if not pi.cameras:
            raise ValueError("缺少对应机位的制图指令，未提交视频")
    start,end=group[0]["fromMs"],group[-1]["untilMs"]
    progress("编写视频提示词",timeline_label(start,end))
    candidates=available if available is not None else (list(pi.cameras.values()) if reuse_only or result is not None else [])
    ids=[c["id"] for c in candidates]
    if not (cache/f"direct-v17-{index}.agent.json").exists() or available is not None:
        coverage["maxImages"]=limits.max_images
    if bridge:
        coverage["bridge"]=bridge["id"]
    instruction=f"""根据全片勘察与本组计划 {compact(group)}，直接用 hypit_direct 写 take 或 keep。仅用下面已完成的原件，不需要再观察图片。可并列提交。
范围 {start}–{end} 毫秒，按实际镜头和动作自主决定内部切点，连续无遗漏。原片全长 {coverage['sourceDurationMs']} 毫秒。{limits.describe()}。frames 可传 []。可以合拍多机位、快切与插镜，也可分别生成。每个 take 写覆盖取用区间的 referenceFromMs、referenceUntilMs，按需要纳入动作准备或收势。提示按参考起点计时，区分上下文与取用时段。取用范围任一处有替换目标即 target=true。无需修改的独立镜头可用 keep，images=[]，写 @video1 的保留依据。
统一图节点 {pi.look}。已交付的带景机位原件与原片毫秒点、选帧依据：{compact(candidates)}。按实际视角自由组合并优先复用。每个目标出镜 take 的 images 第一项为统一图，其后放适合本镜的带景原件。personReferences 按各图片再加视频的顺序，逐项判断素材是否含人（包括配角）。
每段提示独立明确改谁及如何改变。@image1 统一白底图只定身份、服装、体型和细节，白底不入景；从 @image2 开始逐项写明带景机位图对应的视角、替换后构图和空间关系。@video1 决定动作、节奏、机位、背景和声音，保留原生同步音画、人物原始远近和落脚、接触与遮挡。continuity 明确首次露出至离画、转身、遮挡和再次入画始终保持替换后的身份和服装一致，其他人物和场景尽量不变。"""
    if bridge:
        instruction+=f"\n前段实际选用的衔接帧 {compact(bridge)}。仅当开头需延续该状态且画面可靠时，在 images 末尾追加其 id，逐项标明是否含人，按对应 @image 序号说明仅延续人物状态、空间、动作和背景，不作为首尾帧。不适合就省略。"
    reply=pi.ask(f"direct-v17-{index}","direct",instruction,ids,coverage=coverage)
    if not reply["ops"] or any(d["action"] not in ("take","keep") for d in reply["ops"]):
        raise ValueError("没有有效的视频制作指令，已保留现有素材")
    return sorted(reply["ops"],key=lambda d:d["fromMs"])


def reference_window(source,direction,fps,limits):
    a,b,lo,hi=(round(direction[x]*fps/1000) for x in ("fromMs","untilMs","referenceFromMs","referenceUntilMs"))
    total=round(source["durationMs"]*fps/1000)
    if not 0<=lo<=a<b<=hi<=total or not limits.min_ref*fps<=(hi-lo)*1000<=limits.max_ref*fps:
        raise ValueError("参考时间范围不符合所选模型要求")
    return a,b,lo,hi


def prepare_motions(source,directions,index,fps,size,limits):
    """Share only identical reference windows, never the take or its trim."""
    windows={}
    files={}
    for n,d in enumerate(directions):
        if d["action"]!="take":
            continue
        _,_,lo,hi=reference_window(source,d,fps,limits)
        key=f"take{index}-{n}"
        name="motion-"+key
        # Existing per-take files may already be pinned to accepted orders.
        if (lo,hi) not in windows or (cache/(name+".window.json")).exists() or (assets/(name+".mp4")).exists():
            file=clip_file(source,lo,hi,fps,size,name)
            windows.setdefault((lo,hi),file)
        else:
            file=windows[lo,hi]
        files[key]=file
    pending=list(dict.fromkeys(file for file in files.values() if file!=source["name"]))
    uploaded=dict(zip(pending,upload_group(pending),strict=True)) if pending else {}
    uploaded[source["name"]]=source
    return {key:uploaded[file] for key,file in files.items()}


def video_order(pi, direction, catalogs, size, key, fps, motions=None, bridge=None):
    source=pi.nodes["source"]
    limits=Limits.read(pi.spec,catalogs["video"])
    a,b,lo,hi=reference_window(source,direction,fps,limits)
    images=direction["images"]
    linked=bool(bridge and images and images[-1]==bridge["id"])
    views=images[1:-1] if linked else images[1:]
    if linked and (a!=bridge["end"] or pi.nodes[images[-1]]["version"]!=bridge["version"]):
        raise ValueError("上一段衔接素材与本次取用边界不符")
    if len(images)>limits.max_images:
        raise ValueError("所选机位超过模型参考图数量")
    if direction["target"]:
        cameras={v["id"]:v for v in pi.cameras.values()}
        if (not views or images[0]!=pi.look or not set(views)<=cameras.keys()
                or len(set(images))!=len(images) or not direction.get("continuity","").strip()):
            raise ValueError("出镜段须依次附统一图、对应带景机位原件及一致性指令")
        if any(cameras[k]["version"]!=pi.nodes[k]["version"] for k in views):
            raise ValueError("机位图与制图回执版本不符")
        for k in images:
            m=pi.nodes[k]
            if sha(assets/m["name"])!=m["sha256"]:
                raise ValueError("已核实的参考图片原件发生变化")
    elif images:
        raise ValueError("纯配角段不使用主角参考图")
    if direction.get("inputVersions")!=input_versions(pi.nodes,images) or sha(assets/source["name"])!=source["sha256"]:
        raise ValueError("定稿引用的原片、图片版本或顺序已变化")
    tokens=re.findall(r"@(?:image|video)\d+",direction["prompt"]+"\n"+direction.get("continuity",""),re.I)
    if set(tokens)!={"@video1",*(f"@image{i+1}" for i in range(len(images)))}:
        raise ValueError("视频提示引用与本次实际素材不一致")
    motion=motions[key] if motions is not None else clip(source,lo,hi,fps,size,"motion-"+key)
    if (motion["role"]!="video" or motion["audio"]!=source["audio"]
            or sha(assets/motion["name"])!=motion["sha256"]):
        raise ValueError("参考片段或原片音轨不匹配")
    refs=[pi.nodes[k] for k in images]+[motion]
    refs=[dict(r,personReference=p) for r,p in zip(refs,direction["personReferences"],strict=True)]
    params={"/duration":limits.seconds(hi-lo,fps),"/ratio":pi.spec["ratio"],"/resolution":pi.spec["resolution"]}
    request=order(dict(direction,key=key),"video",refs,params,catalogs)
    # Keep the chosen frame associations in the private order. task_input
    # forwards only actual media references and the final prompt.
    if images:
        request["cameraSources"]=[cameras[k] for k in views]
    if linked:
        request["bridgeSource"]=bridge
    return request, a-lo


def accepted_takes(index):
    """Read only immutable video orders from a pre-v1.7 build, never its camera decisions."""
    if (cache/f"direct-v17-{index}.pi.json").exists():
        return None
    orders={}
    for path in cache.glob("movies[0-9]*.build.json"):
        if not re.fullmatch(r"movies\d+\.build\.json",path.name):
            continue
        for item in load(path.with_name(path.name.replace(".build.",".orders."))):
            if item["id"].startswith(f"take{index}-"):
                orders[item["id"]]=item
    if not orders:
        return None
    # Only a run already bound to these accepted orders can supply the edit
    # windows. No unsent drafts, supplementary images or review verdicts.
    runs={item["run"] for item in orders.values()}
    for path in cache.glob(f"review{index}-*.pi.json"):
        saved=load(path)
        if runs!={saved["run"]}:
            continue
        ops=sorted(saved["ops"],key=lambda d:d["fromMs"])
        matching={f"take{index}-{n}":"\n".join(filter(None,[d["prompt"],d.get("continuity")]))
                  for n,d in enumerate(ops) if d["action"]=="take"}
        if matching=={key:item["prompt"] for key,item in orders.items()}:
            return ops,orders
    raise ValueError("已受理的视频无法匹配原定稿区间，已保留原任务")


def produce(pi,plan,look,catalogs):
    project.setup()
    size=SIZES[pi.spec["ratio"]]
    source=pi.nodes["source"]
    fps=round(float(Fraction(source["rate"])))
    if fps not in (24,25,30,50,60):
        fps=30
    pi.fps,pi.shots=fps,plan["shots"]
    total=round(source["durationMs"]*fps/1000)
    pi.cameras={}
    cuts=[]
    issues=[]
    end=0
    # A resumed job retains the originally scheduled review groups.
    manifest=cache/"review-groups.json"
    survey=load(cache/"survey.pi.json")
    limit=survey.get("imageLimit") or rpc("agentStatus",id=survey["run"])["imageLimit"]
    pi.look=prepare_images(pi,"look",look,catalogs,size)[0]["id"]
    binding=pin_appearance(pi.nodes["identity"],pi.nodes[pi.look])
    scheduling=cache/"scheduled.json"
    if not scheduling.exists() and not any(cache.glob("v*.orders.json")) and not any(cache.glob("movies*.build.json")) and not any(cache.glob("direct-*.agent.json")):
        save(scheduling,dict(version=1))
    if scheduling.exists():
        from schedule import run_ready
        return run_ready(pi,plan,catalogs,size,binding,limit)
    batches=load(manifest) if manifest.exists() else save(manifest,list(windows(plan,limit)))
    orders=[]
    fresh=[]
    spans=[]
    for idx,group in enumerate(batches,1):
        progress("准备各视角的参考图",timeline_label(group[0]["fromMs"],group[-1]["untilMs"]))
        following=batches[idx] if idx<len(batches) and not batches[idx][0].get("continues") else None
        saved=accepted_takes(idx)
        directions=saved[0] if saved else direct(pi,idx,group,catalogs,size,following)
        if not saved:
            progress("准备对应的参考视频",timeline_label(group[0]["fromMs"],group[-1]["untilMs"]))
            motions=prepare_motions(source,directions,idx,fps,size,Limits.read(pi.spec,catalogs["video"]))
        group_start=len(spans)
        for n,d in enumerate(directions):
            a,b=round(d["fromMs"]*fps/1000),round(d["untilMs"]*fps/1000)
            if a!=end or b<=a or b>total:
                raise ValueError(f"Pi 定稿时间范围不连续 {end} → {a}–{b}")
            target=any(s["target"] and s["fromMs"]<d["untilMs"] and s["untilMs"]>d["fromMs"] for s in plan["shots"])
            if d["target"]!=target:
                raise ValueError("定稿与勘片的目标出镜记录不一致")
            if d["action"]=="keep":
                if target or d["images"] or (not saved and d.get("inputVersions")!=input_versions(pi.nodes,[])):
                    raise ValueError("原样保留需要无替换目标的对应原片")
                spans.append((None,a,b,a))
                end=b
                continue
            key=f"take{idx}-{n}"
            if saved:
                request=saved[1][key]
                offset=a-round(d["referenceFromMs"]*fps/1000)
                if offset<0 or any(sha(assets[m["name"]])!=m["sha256"] for m in request["refs"]):
                    raise ValueError("已受理的参考区间或素材与原件不符")
            else:
                request,offset=video_order(pi,d,catalogs,size,key,fps,motions)
                fresh.append(request)
            orders.append(request)
            spans.append((key,a,b,offset))
            end=b
        if len(spans)==group_start or end!=round(group[-1]["untilMs"]*fps/1000):
            raise ValueError("Pi 尚未完整定稿")
        # A visual attention window is not a dependency. Hold its directions
        # until an actual continuation needs a result, then let Hypit schedule
        # the entire independent batch together.
        if idx<len(batches) and not batches[idx][0].get("continues"):
            continue
        verify_appearance(binding,fresh)
        result={}
        if orders:
            pending=[(a,b) for key,a,b,_ in spans if key is not None]
            interval=timeline_label(round(pending[0][0]*1000/fps),round(pending[-1][1]*1000/fps))
            progress("生成视频",interval if len(orders)==1 else f"{interval} · 本批 {len(orders)} 段")
            result=project.run(f"movies{idx}",orders,catalogs)
        returned=[(source if key is None else result[key],a,b,offset) for key,a,b,offset in spans]
        cuts.extend(review(pi,plan,returned,fps,issues))
        orders=[]
        fresh=[]
        spans=[]
    if end!=total:
        raise ValueError("成片时间线未覆盖全片")
    deliver(source,cuts,size,fps,issues)
