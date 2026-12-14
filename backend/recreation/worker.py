"""One Studio job, from bound Resource IDs to a verified final Resource."""
import json
import subprocess
import sys
import traceback
from fractions import Fraction

from capabilities import Limits, variant
from studio import assets, cache, cached, Director, load, media, progress, rpc, save


def prepare_source(spec):
    ref = spec.get("snapshot",{}).get("referenceVideo",{})
    start,end = ref.get("trimStartMs",0),ref.get("trimEndMs",0)
    crop=ref.get("crop")
    if not start and not crop and not end:
        return media("source.mp4",spec["source"])
    original=media("input.mp4",spec["source"])
    if (type(start) is not int or type(end) is not int or not 0<=start<end or start>=original["durationMs"]
            or ref.get("resourceId")!=spec["source"]):
        raise ValueError("请重新选择参考范围")
    if end>original["durationMs"]+42:
        # Browser duration may include an audio tail beyond the last frame.
        # Accept the actual container endpoint, not arbitrary out-of-bounds edits.
        length=subprocess.check_output(["ffprobe","-v","error","-show_entries","format=duration",
                                        "-of","default=noprint_wrappers=1:nokey=1",str(assets/"input.mp4")],
                                       timeout=20)
        if abs(end-round(float(length)*1000))>1:
            raise ValueError("请重新选择参考范围")
        end=original["durationMs"]
    if not start and not crop and abs(end-original["durationMs"])<=42:
        return media("source.mp4",spec["source"])
    if spec.get("parent"):
        # A revision inherits the server-validated input and timeline. It
        # must compare the very same trimmed Resource, not a new rendition.
        import os
        from pathlib import Path
        from edit import reuse
        parent=Path(os.environ["STUDIO_RECREATION_PARENT"])
        prior=load(parent/"intent.json")
        if prior["source"]!=spec["source"] or prior.get("snapshot",{}).get("referenceVideo")!=ref:
            raise ValueError("复查的参考视频或区间不一致")
        return reuse(parent,load(parent/"facts/source.mp4.json"))
    vf="setpts=PTS-STARTPTS"
    if crop:
        x,y,w,h=[float(crop[k]) for k in ("x","y","width","height")]
        if not (0<=x<x+w<=1.00001 and 0<=y<y+h<=1.00001):
            raise ValueError("请重新选择裁剪范围")
        vf+=f",crop=iw*{w}:ih*{h}:iw*{x}:ih*{y}"
    # The intent is immutable for this workspace. A resumed take must use the
    # exact same original trim, including its audio and resource version.
    receipt=cache/"source-window.json"
    window=dict(original=original["sha256"],start=start,end=end,crop=crop)
    if receipt.exists() and load(receipt)!=window:
        raise ValueError("原片或裁剪范围与已受理任务不一致")
    if (cache/"source.mp4.json").exists():
        saved=cached("source.mp4")
        if not saved:
            saved=media("source.mp4",load(cache/"source.mp4.json")["resourceId"])
        if saved["audio"]!=original["audio"] or abs(saved["durationMs"]-(end-start))>85:
            raise ValueError("已保存的原片区间或音轨不符")
        return saved
    save(receipt,window)
    from produce import ffmpeg
    ffmpeg(assets/"input.mp4",assets/"source.mp4","-ss",str(start/1000),"-t",str((end-start)/1000),
           "-vf",vf,"-c:v","libx264","-crf","16","-c:a","aac","-movflags","+faststart")
    return media("source.mp4")


def survey(pi, limits):
    length = pi.nodes["source"]["durationMs"]
    # An accepted plan is immutable on resume. New observation requirements
    # must not re-plan an already paid project or invalidate its receipts.
    if (cache/"appearance.json").exists() and (cache.parent/"plan.json").exists():
        return load("plan.json")
    note=f"""独立勘片，片长 {length} 毫秒。通过 canvas_inspect_image 看用户图、用 videoOverview 看全片，按实际变化自行选择 frameTimesMs 清晰原帧；取帧失败先缩小批次，不能只凭缩略总览定稿。确认每次目标出现、配角、道具和遮挡关系。区分同一连续动作的短暂遮挡（occlusion=true）和独立插镜（occlusion=false）。按动作与切镜决定制作区间，标出连续动作需要前一段结果的情况。当前视频模型 {limits.describe()}；取用可以更短，禁止按上限平均分段。shots 和 cuts 各自覆盖 0 到 {length} 毫秒，无重叠遗漏。仅输出 JSON：
{{"brief":"角色辨认和统一外观、动作目标","anchorMs":整数,"shots":[{{"fromMs":整数,"untilMs":整数,"at":整数,"target":布尔,"occlusion":布尔,"seen":"可见部位、朝向、动作","view":"需要的视角"}}],"cuts":[{{"fromMs":整数,"untilMs":整数,"why":"动作依据","continues":是否依赖上一段的实际动作衔接,"cameraMs":[需制图或复用的代表性原帧绝对毫秒],"riskMs":[回片需重点对照的原片毫秒]}}]}}。
cuts 是你选择的制作组。按节奏、叙事、参考上限和成本自主组织，多机位与静物插镜可以同拍，快切闪镜可合可分，不必按每个出镜或遮挡拆单。无需修改的独立插镜可直接保留。每组有目标时列出所需代表帧，类似视角引用同一毫秒点，可跨组复用；无需造型写 []。仅连续动作确实要等前段结果才设 continues=true。若刻意重复已安排的相同画面，可用 reuseFromMs 指定较早制作组内对应起点，取用相同长度的实际成片画面，不再生成。转身、遮挡、重入、身份和动作切换用 riskMs 标重点。素材未生成，暂不写最终词。"""
    result=pi.ask("survey","survey",note)
    if not surveyed(pi, result, length):
        result=pi.ask("survey-detail","survey",note+"\n上次缺少原图、全片总览或清晰原帧回执。请保留清晰帧额度，先小批量核实主体和切换点。")
        if not surveyed(pi, result, length):
            raise ValueError("尚未看完整片总览、用户图和清晰原帧，未发起图像或视频生成")
    answer=result["answer"]
    plan = json.loads(answer[answer.index("{"):answer.rindex("}")+1])
    prev=0
    for shot in plan["shots"]:
        if (shot["fromMs"]!=prev or not prev<=shot["at"]<shot["untilMs"]
                or type(shot["target"]) is not bool or type(shot.get("occlusion",False)) is not bool):
            raise ValueError("请核对镜头时间、目标出现和遮挡记录")
        prev=shot["untilMs"]
    if abs(prev-length)>42 or not plan["shots"] or plan["shots"][-1]["at"]>=length:
        raise ValueError("勘片未覆盖完整时间线")
    plan["shots"][-1]["untilMs"]=length
    cuts = plan["cuts"]
    if not cuts or abs(cuts[-1]["untilMs"]-length)>42:
        raise ValueError("勘片未覆盖完整时长")
    cuts[-1]["untilMs"]=length
    prev=0
    for cut in cuts:
        # A group may include any number of retained inserts and takes.
        # Only the actual take's reference window is a model input.
        if cut["fromMs"]!=prev or cut["untilMs"]<=prev or type(cut.get("continues",False)) is not bool:
            raise ValueError("制作区间不连续或前后依赖无效")
        for field in ("cameraMs","riskMs"):
            if any(type(ms) is not int or not 0<=ms<length for ms in cut.get(field,[])):
                raise ValueError("代表帧或回看时间不在原片内")
        reuse=cut.get("reuseFromMs")
        if reuse is not None and (type(reuse) is not int or reuse<0 or reuse+cut["untilMs"]-prev>prev):
            raise ValueError("复用区间必须来自此前已安排的画面")
        prev=cut["untilMs"]
    return save("plan.json", plan)


def surveyed(pi,result,length):
    views=result.get("observations",[])
    if not any(v["nodeId"]=="identity" and v["viewVersion"]==pi.nodes["identity"]["version"] for v in views):
        return False
    source=[v for v in views if v["nodeId"]=="source" and v.get("sourceVersion")==pi.nodes["source"]["version"]]
    end=0
    for start,until in sorted((v.get("fromMs",0),v["untilMs"]) for v in source if v.get("videoOverview")):
        if start>end:
            return False
        end=max(end,until)
    return end>=length and any("requestedMs" in v for v in source)


def main():
    spec=load("intent.json")
    assets.mkdir(exist_ok=True)
    cache.mkdir(exist_ok=True)
    from edit import resume_delivery
    if resume_delivery(spec):
        return
    progress("核对素材与所选模型")
    nodes={"source":prepare_source(spec),"identity":media("identity.img",spec["identity"])}
    extra=[]
    for n,rid in enumerate(spec.get("images",[]),2):
        key=f"reference-{n}"
        nodes[key]=media(key+".img",rid)
        extra.append(key)
    for n,rid in enumerate(spec.get("styleImages",[]),1):
        key=f"style-{n}"
        nodes[key]=media(key+".img",rid)
        extra.append(key)
    pi=Director(spec,nodes)
    if spec.get("optimize"):
        progress("结合原片和图片优化要求")
        reply=pi.ask("optimize","survey","先看所有用户图片和 source 视频总览，再核对主体清晰帧。保留用户原意，结合人物、动作、场景和保留项写一段可直接使用的简短中文复刻要求。不要编造身份，不要输出说明、模型指令或分镜。", extra)
        return rpc("suggestion",detail=reply["answer"])
    catalogs={}
    routes=load("run.json").get("videoRetries",[])
    if routes:
        spec["video"]=routes[-1]["model"]
        catalogs["retries"]=routes
    for role in (() if spec.get("parent") and not spec.get("redo") else ("image","video")):
        catalogs[role]=rpc("catalog",kind=role,name=spec[role])
        suffix="-"+str(len(routes)) if routes and role=="video" else ""
        save(cache/(role+suffix+"-catalog.json"), catalogs[role])
    if spec.get("parent"):
        from edit import revise
        from produce import SIZES
        fps=round(float(Fraction(nodes["source"]["rate"])))
        return revise(pi,catalogs,SIZES[spec["ratio"]],fps if fps in (24,25,30,50,60) else 30)
    image_variant=variant(catalogs["image"])
    image_refs=next(r for r in image_variant["native_reference_inputs"] if r["field"]=="reference_image")
    if len(extra)+2>image_refs["max_items"]:
        raise ValueError("原帧与所选图片合计超出当前图片模型的参考数量，请减少图片或调整模型")
    limits=Limits.read(spec,catalogs["video"])
    progress("Pi 正在观察全片和目标")
    plan=survey(pi,limits)
    pi.brief=plan["brief"]
    progress("准备统一造型")
    look=pi.ask("look","look",f"""勘片后建议时刻 {plan['anchorMs']} ms。先分别看所有用户图片和 source 清晰原帧。统一造型将供整部作品复用，画清目标身份、服装、体型、材质和外观细节，优先选择最能辨清正面或斜正面的无遮挡视角，特殊透视和局部遮挡仅供对应机位。只换衣时保留角色原有脸型、年龄感、五官、轮廓、头身比例和原片画风。再用 hypit_direct 的 look 指令让图片模型直接生成纯白背景的统一造型图，images 依次传 {['identity']+extra}。@image1 原帧，从 @image2 起依次引用用户图，逐张说明用途。实际提示必须写明纯白背景，不能用浅灰、透明或场景底。只画替换后的完整目标，去掉临时道具和配角。不要写视频指令。""",extra)["ops"]
    if len(look)!=1 or look[0]["action"]!="look":
        raise ValueError("缺少统一造型指令")
    from produce import produce
    produce(pi,plan,look,catalogs)


if __name__=="__main__":
    try:
        main()
    except Exception as e:
        traceback.print_exc(file=sys.stderr)
        try:
            rpc("failed",detail=str(e).split("https:")[0][:320])
        except Exception:
            pass
        sys.exit(1)
