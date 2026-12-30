"""Review the actual returns. One continuous trim per take, using the audio from the same frames."""
import os
import hashlib
from pathlib import Path
import re
import shutil
import subprocess

import project
from studio import assets, bind, cache, compact, load, media, probe, progress, rpc, save, sha


def select_window(direction, key, a, b, available, fps):
    offset = direction["offsetFrames"]
    if (direction["action"] != "select" or direction["key"] != key or type(offset) is not int
            or offset < 0 or offset + b - a > available):
        raise ValueError("回片选段超出可取用时间")
    if not any(offset <= round(t * fps / 1000) < offset + b - a for t in direction["frames"]):
        raise ValueError("未核实所选区间内的实际回片")
    issue = None
    if direction.get("issue"):
        start, end = direction["issueFromMs"], direction["issueUntilMs"]
        length = round((b - a) * 1000 / fps)
        if not 0 <= start < end <= length:
            raise ValueError("问题时间超出所选片段")
        base = round(a * 1000 / fps)
        issue = dict(segment=key, segmentFromMs=base,segmentUntilMs=round(b*1000/fps),
                     fromMs=base+start, untilMs=min(base+end, round(b*1000/fps)),
                     message=direction["issue"][:250])
    return offset, issue


def review_pairs(shots,a,b,preferred,fps):
    """Prefer Pi's observed changes in viewpoint; reserve image slots for re-entry checks."""
    frames={a,b-1}
    for s in shots:
        if s.get("target") and "at" in s:
            t=round(s["at"]*fps/1000)
            if a<=t<b:
                frames.add(t)
    ordered=sorted(frames)
    if len(ordered)>3:
        ordered=[ordered[0],min(ordered[1:-1],key=lambda t:abs(2*t-a-b)),ordered[-1]]
    return [dict(sourceMs=round(t*1000/fps),takeMs=round((t-a+preferred)*1000/fps)) for t in ordered]


def review(pi, plan, cuts, fps, issues, only=None, reuse_valid=None, continuation=False):
    # Reopen the original observation only for an already started pre-batch edit.
    if any((cache/("edit-"+Path(m["name"]).stem+".agent.json")).exists() for m,*_ in cuts):
        return resume_edit(pi,plan,cuts,fps,issues,only,reuse_valid)
    from inspection import inspect_returns
    return inspect_returns(pi,plan,cuts,fps,issues,only,reuse_valid,continuation)


def resume_edit(pi, plan, cuts, fps, issues, only=None, reuse_valid=None):
    selected = []
    for m, a, b, nominal in cuts:
        key = Path(m["name"]).stem
        if key == "source" or (only and key != only):
            selected.append((m, a, b, nominal))
            continue
        prior=reuse_valid/"facts"/("edit-"+key+".pi.json") if reuse_valid else None
        shots = [s for s in plan["shots"] if s["fromMs"] < round(b*1000/fps) and s["untilMs"] > round(a*1000/fps)]
        available = round(m["durationMs"]*fps/1000)
        if available < b-a:
            raise ValueError("回片无足够画面，不能重复补帧")
        preferred = min(nominal, available-(b-a))
        pairs=review_pairs(shots,a,b,preferred,fps)
        if prior and prior.exists():
            verified=load(prior)
            if len(verified["ops"])==1:
                op=verified["ops"][0]
                if (op.get("originalVersions") and op.get("reviewPairs")==pairs and op.get("offsetFrames")==preferred
                        and all(v.get("sourceVersion")==pi.nodes["source"]["version"] for v in op["originalVersions"])
                        and all(v.get("sourceVersion")==m["version"] for v in op["versions"][:-1])
                        and op["versions"][-1]["viewVersion"]==pi.nodes[pi.look]["version"]):
                    try:
                        offset,issue=select_window(op,key,a,b,round(m["durationMs"]*fps/1000),fps)
                    except ValueError:
                        pass
                    else:
                        save(cache/prior.name,verified)
                        selected.append((m,a,b,offset))
                        if issue:issues.append(issue)
                        continue
        start, end = round(a*1000/fps), round(b*1000/fps)
        pi.nodes[key] = m
        bind(pi.nodes)
        progress("回看并剪辑", f"{start/1000:.1f}–{end/1000:.1f} 秒")
        note = f"""本轮是剪辑回片。原片 source 取用全片 {start}–{end} ms 的内容，勘片记录：{compact(shots)}。
回片视频节点 {key}，时长 {m['durationMs']} ms；统一造型图 {pi.look}。
分开调用 canvas_inspect_image：看统一造型、回片 videoOverview，再分别查看 source 的 frameTimesMs={compact([p['sourceMs'] for p in pairs])} 和 {key} 的 frameTimesMs={compact([p['takeMs'] for p in pairs])}。这是初始剪辑位置的逐项对照；frames 须包含上述全部回片请求时刻。另按需查看回片中每次重新出现和切入后的第一瞬间、旧人物及服饰闪回。总览不能作为清晰帧依据。
逐对比较头顶到脚底约占画高多少、脚相对地面标志的位置、背景固定物的大小与位置。evidence 写出前后对照。若原镜头和背景稳定，人物却明显靠近、变大或缩小，按明显比例漂移记录 issue 和时间。原片本身的走近、运镜、弯腰或正常姿态差异不算。不要为修正大小而裁切放大画面。
核对原片与回片相应时刻的固定景物、光线、配角及遮挡，尤其是动作交接、手持物变化和段内突然换景。原片正常切镜、运镜与主体遮挡不算错误。若原片连续而回片背景突然换掉、冒出白底或配角被替换，用前后清晰帧核实，剪不掉的明显异常也应写入 issue，优先级低于身份穿帮。
按 {fps} fps 在回片连续选取 {b-a} 帧；offsetFrames 可选 0 到 {available-(b-a)}（含），原计划 {preferred}。尽量保留动作与切镜，不牺牲内容去隐藏错误。若无改善沿用原偏移。
仅调用一次 hypit_direct，key={key}，frames 只填实际看过的回片毫秒点，images=["{pi.look}"]。剪后仍有原人物、旧造型闪现时优先标出；若身份稳定，但人物大小明显漂移、关键道具瞬间换手、消失或穿过身体，也要用跳变前后清晰帧核实，写入 issue，不能只写在 evidence。只标最明确的一处，issueFromMs/issueUntilMs 在剪后本段 0–{round((b-a)*1000/fps)} 毫秒内。正常换手、自然遮挡、取用范围外的变化、轻微构图差异无需标注。不重新生成。"""
        if reuse_valid:
            note+=f"\n这是已交付作品的复查，只标问题。不得移动原剪辑点，offsetFrames 必须为 {preferred}，不使用任何取用范围外的内容。"
        try:
            reply = pi.ask("edit-"+key, "edit", note, ["source"], source=key,coverage=dict(reviewPairs=pairs))
            if len(reply["ops"]) != 1:
                raise ValueError("没有唯一可校验的剪辑决定")
            op=reply["ops"][0]
            if reuse_valid and op.get("offsetFrames")!=preferred:
                raise ValueError("复查不能改变原剪辑窗口")
            offset, issue = select_window(op, key, a, b, available, fps)
        except (ValueError, KeyError, TypeError, RuntimeError) as err:
            # A missing review is not a finding and must not enable a paid redo.
            save(cache/("unreviewed-"+key+".json"), dict(reason=str(err)[:240]))
            offset, issue = preferred, None
        if issue:
            issues.append(issue)
        selected.append((m, a, b, offset))
    return selected


def quiet_reference(source):
    if not source.get("audio"):
        return True
    result=subprocess.run(["ffmpeg","-nostdin","-hide_banner","-i",str(assets/source["name"]),
        "-map","0:a:0","-vn","-af","volumedetect","-f","null","-"],
        capture_output=True,timeout=120)
    peak=re.search(rb"max_volume:\s*(-?[\d.]+) dB",result.stderr)
    return bool(not result.returncode and peak and float(peak[1]) <= -85)


def render_receipt(source,cuts,size,fps,issues,restore):
    return dict(version=1,intent=sha("intent.json"),source=source["sha256"],
                timeline=hashlib.sha256(compact([list(c) for c in cuts]).encode()).hexdigest(),
                size=list(size),fps=fps,issues=issues,restore=restore)


def resume_delivery(spec):
    """A render is independent of the current model catalog, Pi and paid tasks."""
    record=cache/"delivery.json"
    legacy=not record.exists()
    if legacy and not (cache/"film.build.json").exists():
        return False
    if spec.get("optimize") or (spec.get("parent") and not spec.get("redo")):
        raise ValueError("此请求不应重新合成")
    from fractions import Fraction
    from produce import SIZES
    source=load(cache/"source.mp4.json")
    if not spec.get("snapshot",{}).get("referenceVideo",{}).get("crop") and source["resourceId"]!=spec["source"]:
        ref=spec.get("snapshot",{}).get("referenceVideo",{})
        if not (ref.get("trimStartMs") or ref.get("trimEndMs")):
            raise ValueError("原参考视频不一致")
    fps=round(float(Fraction(source["rate"])))
    fps=fps if fps in (24,25,30,50,60) else 30
    size=SIZES[spec["ratio"]]
    cuts=load("timeline.json")
    if not cuts or cuts[-1][2]!=round(source["durationMs"]*fps/1000):
        raise ValueError("合成时间线未覆盖原片")
    run=load("run.json")
    if run["id"]!=spec["commandId"]:
        raise ValueError("原工程编号不一致")
    restore=run.get("muted",False)
    issues=[]
    if legacy:
        if spec.get("parent"):
            raise ValueError("旧修订工程缺少合成记录")
        for m,a,b,offset in cuts:
            if m==source:
                continue
            key=Path(m["name"]).stem
            if not re.fullmatch(r"take\d+-\d+",key):
                raise ValueError("待恢复的回片无效")
            if (cache/("unreviewed-"+key+".json")).exists():
                continue
            op,=load(cache/("edit-"+key+".pi.json"))["ops"]
            chosen,issue=select_window(op,key,a,b,round(m["durationMs"]*fps/1000),fps)
            if chosen!=offset:
                raise ValueError("剪辑回执与时间线位置不一致")
            if issue:
                issues.append(issue)
    else:
        saved=load(record)
        issues=saved["issues"]
        if spec.get("parent") and saved["restore"]:
            restore=True
        if saved!=render_receipt(source,cuts,size,fps,issues,restore):
            raise ValueError("原剪辑记录、原声选择或合成时间线已变化")
    for item in [source,*(m for m,*_ in cuts)]:
        name=item["name"]
        if not re.fullmatch(r"[a-zA-Z0-9_-]+\.mp4",name) or load(cache/(name+".json"))!=item:
            raise ValueError("合成输入与原素材回执不一致")
        if media(name,item["resourceId"])!=item:
            raise ValueError("恢复的素材与原件不一致")
    project.setup()
    pi=None
    if (cache/"film-review-context.json").exists():
        from studio import Director
        saved=load(cache/"film-review-context.json")
        nodes={"source":source,"identity":load(cache/"identity.img.json"),saved["look"]:saved["material"]}
        pi=Director(spec,nodes)
        pi.look=saved["look"]
        pi.brief=load("plan.json")["brief"]
    deliver(source,cuts,size,fps,issues,restore,pi=pi)
    return True


def deliver(source, cuts, size, fps, issues, inherited_audio=False, reviewed_parent=None,pi=None):
    progress("合成并保存作品")
    restore = inherited_audio or load("run.json").get("muted", False)
    if pi:
        save(cache/"film-review-context.json",dict(look=pi.look,material=pi.nodes[pi.look]))
    if reviewed_parent:
        if cuts!=[tuple(cut) for cut in load(reviewed_parent/"timeline.json")]:
            raise ValueError("复查取用范围与已交付作品不一致")
        save("timeline.json",cuts)
        item=load(reviewed_parent/"facts/readback.mp4.json")
        final=assets/reuse(reviewed_parent,item)["name"]
        resource=item
    else:
        if not (cache/"delivery.json").exists() and not (cache/"film.build.json").exists():
            save("timeline.json",cuts)
            save(cache/"delivery.json",render_receipt(source,cuts,size,fps,issues,restore))
        final = project.compose(cuts, *size, fps, original_audio=source if restore else None)
        resource = media(final.name)
    meta = probe(final)
    if abs(meta["durationMs"]-source["durationMs"]) > 1000/fps or not meta["audio"]:
        raise ValueError("成片时长或音轨与预期不符")
    saved = media("readback.mp4", resource["resourceId"])
    if saved["sha256"] != sha(final):
        raise ValueError("回存原件不一致")
    source_quiet=quiet_reference(source)
    if pi:
        from inspection import audio_facts,inspect_film
        measured=audio_facts(final,fps,cuts[-1][2])
        measured.update(quiet=quiet_reference(saved),sourceQuiet=source_quiet,originalAudioRestored=restore)
        inspect_film(pi,saved,cuts,fps,issues,measured)
    reviews=[cache/("edit-"+Path(m["name"]).stem+".pi.json") for m,*_ in cuts if m["name"]!="source.mp4"]
    paired=all(file.exists() and any(op.get("originalVersions") for op in load(file)["ops"]) for file in reviews)
    rpc("finish", id=resource["resourceId"], issues=issues, muted=restore,
        pairedReview=paired,quietReference=source_quiet,reviewIncomplete=any(cache.glob("unreviewed-*.json")))


def reuse(parent, item):
    """Copy only the verified media for this user's parent. Never inherit build state."""
    name = item["name"]
    if Path(name).name != name or not re.fullmatch(r"[a-zA-Z0-9._-]+",name):
        raise ValueError("无效的原件路径")
    path = parent/"assets"/name
    if path.is_file() and sha(path) == item["sha256"]:
        shutil.copyfile(path,assets/name)
        return save(cache/(name+".json"),item)
    fetched = media(name, item["resourceId"])
    if fetched["sha256"] != item["sha256"]:
        raise ValueError("原件版本变化")
    return fetched


def splice(cut, replacement, start, end, offset):
    """The old take can cover more than the problem shot. Preserve both handles."""
    material,a,b,old_offset=cut
    if not a<=start<end<=b:
        raise ValueError("选段不在原成片的对应位置")
    out=[]
    if a<start:
        out.append((material,a,start,old_offset))
    out.append((replacement,start,end,offset))
    if end<b:
        out.append((material,end,b,old_offset+end-a))
    return out


def reuse_cameras(pi,parent,original,appearance):
    """Restore only original scene edits pinned by a versioned video order."""
    sources=original.get("cameraSources")
    if not sources:
        return
    images=[r for r in original["refs"] if r["role"]=="image"]
    if original.get("bridgeSource"):
        if not images or images[-1]["version"]!=original["bridgeSource"]["version"]:
            raise ValueError("原衔接图与回执不符")
        images=images[:-1]
    if len(images)!=len(sources)+1 or any(images[0].get(k)!=v for k,v in appearance["look"].items()):
        raise ValueError("原片段的统一造型或机位清单不一致")
    for ref,source in zip(images[1:],sources,strict=True):
        key=source["id"]
        if (key!="scene-"+Path(ref["name"]).stem or ref["version"]!=source["version"]
                or source["ms"] in pi.cameras or key in pi.nodes):
            raise ValueError("重做的机位图与原作品不符")
        current=reuse(parent,ref)
        if current["version"]!=source["version"]:
            raise ValueError("机位原件已变化")
        pi.nodes[key]=current
        pi.cameras[source["ms"]]=source


def redirect(pi,plan,catalogs,size,fps,issue,appearance,original):
    from produce import direct, verify_appearance, video_order
    start,end=pi.spec.get("redoFromMs",0),pi.spec["redoUntilMs"]
    shots=[s for s in plan["shots"] if s["fromMs"]<end and s["untilMs"]>start]
    if not any(s["target"] for s in shots):
        raise ValueError("重做区间没有需要替换的目标")
    pi.brief+=f"\n用户只要求重做 {start}–{end} 毫秒的一个镜头。原回片问题：{issue['message']}。沿用已锁定的统一图和原片动作，使用对应的带景机位图。仅此范围提交一条 take，不要重做其他片段。"
    pi.fps,pi.shots,pi.cameras=fps,plan["shots"],{}
    reuse_cameras(pi,Path(os.environ["STUDIO_RECREATION_PARENT"]),original,appearance)
    bind(pi.nodes)
    group=[dict(fromMs=start,untilMs=end,shots=shots,why="仅重做原作品中指定的出镜区间")]
    directions=direct(pi,"redo",group,catalogs,size,reuse_only=bool(pi.cameras))
    if len(directions)!=1 or directions[0]["action"]!="take" or not directions[0]["target"]:
        raise ValueError("单段重做只能提交一条对应的视频请求")
    d=directions[0]
    if d["fromMs"]!=start or d["untilMs"]!=end:
        raise ValueError("重做取用范围与原作品不一致")
    key="revision-"+hashlib.sha256(pi.spec["commandId"].encode()).hexdigest()[:16]
    request,offset=video_order(pi,d,catalogs,size,key,fps)
    verify_appearance(appearance,[request])
    request["revision"]=pi.spec["commandId"]
    progress("重做所选片段",f"{start/1000:.2f}–{end/1000:.2f} 秒")
    result=project.run("revision",[request],catalogs)[key]
    return request,result,offset


def revise(pi, catalogs, size, fps):
    parent = Path(os.environ["STUDIO_RECREATION_PARENT"])
    project.setup()
    plan = save("plan.json",load(parent/"plan.json"))
    pi.brief = plan["brief"]
    latest=parent/"facts/appearance-white.json"
    appearance = save(cache/"appearance.json",load(latest if latest.exists() else parent/"facts/appearance.json"))
    pi.look = "shared-look"
    pi.nodes[pi.look] = media("shared-look.png",appearance["look"]["resourceId"])
    if (pi.nodes[pi.look]["sha256"] != appearance["look"]["sha256"]
            or pi.nodes["identity"]["sha256"] != appearance["identity"]["sha256"]):
        raise ValueError("不是原作品的统一形象")
    redo = pi.spec.get("redo")
    state = load(parent/"run.json")
    cuts = []
    originals = {}
    for f in sorted((parent/"facts").glob("movies*.orders.json")):
        for o in load(f):
            originals[o["id"]] = o
    timeline=load(parent/"timeline.json")
    review_key=None
    if redo:
        lo,hi=pi.spec.get("redoFromMs",0),pi.spec["redoUntilMs"]
        start,end=round(lo*fps/1000),round(hi*fps/1000)
        issue=next((i for i in state["issues"] if i["segment"]==redo
                    and i["fromMs"]<hi and lo<i["untilMs"]),None)
        if (not issue or redo not in originals or
                sum(Path(m["name"]).stem==redo and a<=start<end<=b for m,a,b,_ in timeline)!=1):
            raise ValueError("未找到唯一的原片段指令")
    for m,a,b,offset in timeline:
        key = Path(m["name"]).stem
        material=pi.nodes["source"] if key=="source" else reuse(parent,m)
        if key!="source" and redo:
            proof=parent/"facts"/("edit-"+key+".pi.json")
            if proof.exists():
                save(cache/proof.name,load(proof))
        if redo and key==redo and a<=start<end<=b:
            order,replacement,new_offset=redirect(pi,plan,catalogs,size,fps,issue,appearance,originals[redo])
            review_key=order["id"]
            originals[review_key]=order
            cuts.extend(splice((material,a,b,offset),replacement,start,end,new_offset))
        else:
            cuts.append((material,a,b,offset))
    save(cache/"movies-archive.orders.json",list(originals.values()))
    issues = [i for i in state.get("issues",[]) if i["segment"]!=redo
              or i["fromMs"]>=hi or i["untilMs"]<=lo] if redo else []
    cuts = review(pi,plan,cuts,fps,issues,review_key,None if redo else parent)
    deliver(pi.nodes["source"],cuts,size,fps,issues,state.get("muted",False),parent if not redo else None,pi)
