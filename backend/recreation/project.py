"""Original Hypit CLI, local runtime, Studio exchange and content receipts."""
import hashlib
import json
import os
from pathlib import Path
import shutil
import subprocess
import threading
import time
from xml.sax.saxutils import escape

from capabilities import seedance_mode
from studio import assets, cache, load, progress, rpc, save, sha, cached, adopt, media, probe


def setup():
    root = Path(os.environ["STUDIO_HYPIT_ROOT"])
    template = Path(__file__).with_name("hypit")
    if not Path("package.json").exists():
        shutil.copytree(template, ".", dirs_exist_ok=True)
    else:
        # Hypit loads project adapters per Build. Update only the Studio
        # adapter; the original project, accepted Builds and receipts stay put.
        adapter = Path("packages/studio/activation.mjs")
        if not adapter.exists() or sha(template/adapter) != sha(adapter):
            staged = adapter.with_suffix(".mjs.part")
            shutil.copyfile(template/adapter, staged)
            staged.replace(adapter)
    settings = load(template/"hypit.runtime.json")
    if os.getenv("STUDIO_HYPIT_CHROME"):
        settings["endpoints"]["html.local"]["config"]["chromePath"] = os.environ["STUDIO_HYPIT_CHROME"]
    save("hypit.runtime.json", settings)
    Path("exchange").mkdir(exist_ok=True)
    Path("node_modules/@oceanway").mkdir(exist_ok=True, parents=True)
    for link, src in [("@hypit",root/"node_modules/@hypit"),
                      ("@oceanway/studio",Path("packages/studio")),
                      ("@oceanway/image26",Path("packages/image26"))]:
        dest=Path("node_modules")/link
        if not dest.exists():
            subprocess.run(["node","-e","require('fs').symlinkSync(process.argv[1],process.argv[2],'junction')",
                            str(src.absolute()),str(dest)],check=True,stdin=subprocess.DEVNULL,stdout=subprocess.DEVNULL)


def cli(*args):
    cli_path=Path(os.environ["STUDIO_HYPIT_ROOT"])/"bin/hypit.mjs"
    runtime=[] if args[0]=="get" else ["--runtime","./hypit.runtime.json"]
    p=subprocess.run(["node",str(cli_path),*args,"--project",".",*runtime,"--json"],
                     stdin=subprocess.DEVNULL,capture_output=True,encoding="utf8",timeout=150)
    if p.returncode and args[0]=="status" and p.stdout.strip().startswith("{"):
        detail=json.loads(p.stdout)
        if detail.get("format")=="hypit.cli-status@1":
            return detail
    if p.returncode:
        save(cache/"cli-error.json",dict(command=args,out=p.stdout[-2400:],err=p.stderr[-800:]))
        raise RuntimeError("Hypit "+args[0]+" 失败，查看 cli-error.json")
    return json.loads(p.stdout)


def markup(orders):
    lines=['<?svml using="@hypit/markup@1"?>','<svml>','<import as="media" from="@hypit/media@1"/>',
           '<import as="text" from="@hypit/text@1"/>','<import as="sd" from="@hypit/seedance@1"/>',
           '<import as="ow" from="@oceanway/image26@1"/>']
    goals=[]
    for order in orders:
        k=order["id"]
        img=order["kind"]=="image"
        params=order["params"]
        lines.append(f'<text:Value id="p-{k}">{escape(order["prompt"])}</text:Value>')
        refs=[]
        for i,r in enumerate(order["refs"]):
            role=r["role"]
            content_type = r.get("mime")
            if content_type not in ("image/png", "image/jpeg", "image/webp", "video/mp4", None):
                raise ValueError("参考文件格式未接入")
            attr = f' media-type="{content_type}"' if content_type else ""
            lines.append(f'<media:{role.title()} id="m-{k}-{i}" src="./assets/{r["name"]}"{attr}/>')
            if not img and type(r.get("personReference")) is not bool:
                raise ValueError("缺少逐项人物标注")
            person='' if img else f' person-reference="{str(r["personReference"]).lower()}"'
            refs.append(f'<{"ow" if img else "sd"}:Reference {role}={{m-{k}-{i}}}{person}/>')
        if img:
            lines.append(f'<ow:Edit id="{k}" size="{params["/size"]}" prompt={{p-{k}}}>')
        else:
            mode = seedance_mode(order["model"]["channelModelKey"])
            lines.append(f'<sd:ReferenceVideo id="{k}" prompt={{p-{k}}} model="{mode}" duration="{params["/duration"]}" resolution="{params["/resolution"]}" aspect-ratio="{params["/ratio"]}" generate-audio="true">')
        lines.extend(refs)
        lines.append("</ow:Edit>" if img else "</sd:ReferenceVideo>")
        goals.append(k+(".image" if img else ".video"))
    return lines,goals


_launch_lock=threading.Lock()


def launch(tag,lines,goals,orders):
    # The original runtime reads the project through one endpoint. Publish the
    # union atomically so another build cannot erase a still queued direction.
    with _launch_lock:
        manifest=Path("approved.json")
        # Reattaching an earlier failed build must not overwrite a retry
        # already accepted under the same logical shot id.
        if (cache/(tag+".build.json")).exists():
            return load(cache/(tag+".build.json"))["build"]["id"]
        active={o["id"]:o for o in load(manifest)} if manifest.exists() and orders else {}
        active.update((o["id"],o) for o in orders)
        save(manifest,list(active.values()))
        return _launch(tag,lines,goals,orders)


def _launch(tag,lines,goals,orders):
    checkpoint=cache/(tag+".build.json")
    if checkpoint.exists():
        return load(checkpoint)["build"]["id"]
    Path(tag+".svml").write_text("\n".join(lines+["</svml>"]),encoding="utf8")
    targets="".join(f'<target output="{g}"/>' for g in goals)
    Path(tag+".svrun").write_text(f'<?svml using="@hypit/markup/run@1"?>\n<svrun version="1"><author source="./{tag}.svml"/>{targets}</svrun>',encoding="utf8")
    plan=save(cache/(tag+".plan.json"),cli("plan",tag+".svrun"))
    if not plan["ok"] or plan["requestIssueCount"] or plan["producerFailureCount"] or plan["providerRequestCount"]!=len(orders):
        raise RuntimeError("Hypit 制作计划不匹配 "+tag)
    return save(checkpoint,cli("build",tag+".svrun","--title","Studio "+tag))["build"]["id"]


def task_input(order,catalog):
    variant=order["model"]["nativeVariantId"]
    command=order["commandId"]
    kind=order["kind"]
    name=catalog["model_name"]
    if name != order["model"]["channelModelKey"]:
        raise ValueError("实际模型与已确认的制作指令不一致")
    platform=dict(variantId=variant,expectedPriceVersion=catalog["price_version"],
                  expectedCapabilityRevision=catalog["capability_revision"],
                  expectedConnectionRevision=catalog["connection_revision"])
    def refs(role):
        return [dict(storageKey="resource:"+r["resourceId"]) for r in order["refs"] if r["role"]==role]
    return dict(commandId=command,platform=platform,prompt=order["prompt"],type="canvas_"+kind,
                operation="image" if kind=="image" else "reference_to_video",model=name,
                input=dict(mode=kind,prompt=order["prompt"],config=dict(**order["model"],model=name,nativeParameters=order["params"]),
                           referenceImages=refs("image"),referenceVideos=refs("video"),
                           metadata=dict(source="canvas",clientOperationId=command)))


def exchange(order,catalog):
    cmd=order["commandId"]
    prefix=Path("exchange")/cmd
    receipt=prefix.with_suffix(".receipt.json")
    sent=prefix.with_suffix(".submission.json")
    if receipt.exists():
        r=load(receipt)
        if r.get("commandId")!=cmd or not sent.exists() or r["taskId"]!=load(sent)["taskId"]:
            raise RuntimeError("生成回执与原提交不一致，已保留原件")
        return r
    if sent.exists():
        task=rpc("poll",commandId=cmd)
    else:
        task=rpc("submit",**task_input(order,catalog))
    if task.get("commandId")!=cmd or task["model"]!=order["model"]["channelModelKey"] or not task.get("id"):
        raise RuntimeError("原任务回执身份不符")
    if sent.exists():
        saved=load(sent)
        if saved.get("commandId")!=cmd:
            raise RuntimeError("提交记录不属于当前命令")
        if saved["taskId"]!=task["id"]:
            # Early parallel workers could save the preceding poll response
            # under a new command. Rebind only a proven duplicate placeholder.
            # Poll is an owner-scoped deterministic lookup, never a submit.
            duplicates=[load(path) for path in prefix.parent.glob("*.submission.json")
                        if path!=sent and load(path)["taskId"]==saved["taskId"]]
            if len(duplicates)!=1 or task.get("promptDigest")!=hashlib.sha256(order["prompt"].encode()).hexdigest():
                raise RuntimeError("原任务回执身份不符")
            other=duplicates[0]["commandId"]
            if not other.startswith("hypit_") or not other[6:].isalnum():
                raise RuntimeError("缺少原命令依据")
            prior=rpc("poll",commandId=other)
            if prior.get("commandId")!=other or prior["id"]!=saved["taskId"]:
                raise RuntimeError("不能确认原回执的归属")
            save(sent,dict(taskId=task["id"],commandId=cmd,replacedPlaceholder=saved["taskId"]))
    else:
        save(sent,dict(taskId=task["id"],commandId=cmd))
    status=task["status"]
    fact=dict(commandId=cmd,taskId=task["id"],status=status,kind=order["kind"],model=task["model"])
    if status in ("failed","cancelled","canceled"):
        raw=json.loads(task["resultJson"] or "{}")
        return save(receipt,dict(**fact,error=task.get("error"),funds=raw.get("fundsState")))
    if status!="succeeded":
        return None
    raw=json.loads(task["resultJson"] or "{}")
    output=(raw.get("outputs") or [{}])[0]
    item=(raw.get("images") or [raw.get("video") or {}])[0]
    resource=output.get("resourceId") or item.get("storageKey","").removeprefix("resource:")
    if not resource:
        return None
    file=order["id"]+(".png" if order["kind"]=="image" else ".mp4")
    material=cached(file,resource)
    if not material:
        try:
            material=adopt(file,rpc("fetch",id=resource,file=file))
        except RuntimeError as exc:
            if not str(exc).startswith(("fetch 502:", "fetch 503:", "fetch 409:")):
                raise
            # One pending original must not prevent polling its siblings.
            if time.time()-sent.stat().st_mtime>7200:
                raise
            return None
    shutil.copyfile(assets/file,prefix.with_suffix(".result"))
    points=(task.get("platformBilling") or {}).get("settledPoints",raw.get("settledPoints"))
    return save(receipt,dict(**fact,material=material,amount=points,resourceId=resource,
                             mime=material["mime"],sha256=material["sha256"]))


def released_outage(receipt, captures, continuing=False):
    if receipt["status"]!="failed" or receipt["kind"] not in ("image","video"):
        return False
    message = receipt.get("error") or ""
    if any(t in message for t in ("版权","审核","copyright","moderation")):
        return False
    task=rpc("poll",commandId=receipt["commandId"])
    if task["id"]!=receipt["taskId"] or task["status"]!="failed":
        return False
    capture=task.get("capture")
    if capture:
        if capture!="approved":
            captures[task["id"]]=capture
            return False
        return released_without_output(receipt,task,approved_capture=True)
    # A response timeout can happen after dispatch. Like an admission failure,
    # it needs explicit Continue and matching, uncharged terminal receipts.
    if message in ("平台服务：平台未接受此次生成请求。","请求失败：等待模型服务响应超时，请求未能正常完成。"):
        if not continuing or task.get("error")!=message:
            return False
        raw=json.loads(task.get("resultJson") or "{}")
        return (receipt.get("funds")=="released" and raw.get("executionState")=="failed"
                and raw.get("outputs")==[] and released_without_output(receipt,task))
    return any(t in message for t in ("模型供应服务暂不可用","连接模型服务失败","模型服务暂时不可用")) and released_without_output(receipt,task)


def released_without_output(receipt,task=None,approved_capture=False):
    task=task or rpc("poll",commandId=receipt["commandId"])
    if task.get("capture") and not approved_capture:
        return False
    raw=json.loads(task["resultJson"] or "{}")
    return (task["id"]==receipt["taskId"] and task["status"]=="failed" and raw.get("fundsState")=="released"
            and raw.get("settledPoints") in (None,"","0",0) and not raw.get("images") and not raw.get("video")
            and not any(o.get("resourceId") for o in raw.get("outputs") or []))


def retry_batch(failed,continuing=False):
    captures={}
    eligible=[released_outage(r,captures,continuing) for r in failed]
    if captures:
        rpc("failedCaptures",taskIDs=sorted(captures))
        if set(captures.values())!={"confirm"}:
            raise RuntimeError("正在核实原结果和费用，已暂停补做。请稍后继续制作。")
        raise RuntimeError("部分素材未能保存，原件不可恢复，预扣已释放。继续制作将重新生成缺失项，保留成功素材。")
    return all(eligible)


def retry_tag(tag):
    legacy=tag+"-recover"
    if len(legacy)<=96 or (cache/(legacy+".build.json")).exists():
        return legacy
    return "retry-"+hashlib.sha256(tag.encode()).hexdigest()[:32]


def audio_copyright(receipt):
    message=(receipt.get("error") or "").lower()
    return (receipt["kind"]=="video" and receipt["status"]=="failed"
            and any(t in message for t in ("音频","音轨","音乐","audio","music"))
            and any(t in message for t in ("版权","copyright")))


def muted_order(order, task_id):
    refs=list(order["refs"])
    original=refs[-1]
    if original["role"]!="video" or not original.get("audio") or sha(assets/original["name"])!=original["sha256"]:
        raise ValueError("未找到对应的带声原片")
    name="silent-"+order["id"]+".mp4"
    if not cached(name):
        subprocess.run(["ffmpeg","-nostdin","-y","-v","error","-i",str(assets/original["name"]),
                        "-map","0:v:0","-c:v","copy","-an",str(assets/name)],timeout=180,check=True)
    meta=probe(assets/name)
    if meta["audio"] or any(meta[k]!=original[k] for k in ("count","rate","width","height","durationMs")):
        raise ValueError("去声参考片段与原画面时间不符")
    refs[-1]=dict(media(name),personReference=original["personReference"])
    return dict(order,refs=refs,retryOf=task_id,withoutAudio=True)


def recover_audio(tag, orders, receipts, catalogs):
    failed=[(o,receipts[o["id"]]) for o in orders if o["id"] in receipts and receipts[o["id"]]["status"]!="succeeded"]
    if not failed or not all(audio_copyright(r) and not o.get("withoutAudio") and o["refs"][-1].get("audio")
                             for o,r in failed):
        return None
    if not all(released_without_output(r) for _,r in failed):
        raise RuntimeError("音频审核未通过，原请求的结算或回执尚未确认")
    if not rpc("audioDecision",taskIDs=[r["taskId"] for _,r in failed]):
        raise RuntimeError("音频版权审核未通过。可去掉失败片段的参考音轨重试，成片使用原片声音。")
    progress("去掉失败片段的参考音轨",f"共 {len(failed)} 段")
    retry=[muted_order(o,r["taskId"]) for o,r in failed]
    # A stopped Hypit build can also leave unscheduled siblings. These have
    # never been submitted; retain their original, unmuted inputs.
    retry.extend(o for o in orders if o["id"] not in receipts)
    saved={k:r["material"] for k,r in receipts.items() if r["status"]=="succeeded"}
    saved.update(run(tag+"-audio",retry,catalogs))
    return saved


def route_retry(tag,orders,receipts,catalogs):
    from capabilities import Limits,variant
    failures=[r for r in receipts.values() if r["status"]!="succeeded"]
    if not failures or not all(r["kind"]=="video" and r["status"]=="failed" and
                               "模型供应服务配置异常" in (r.get("error") or "") for r in failures):
        return None
    if not all(released_without_output(r) for r in failures):
        raise RuntimeError("正在核对失败视频的原件及结算，请稍后继续")
    tasks=sorted(r["taskId"] for r in failures)
    # The user approves the entire recorded failure set. Each independent
    # build can only retry its own failed members of that exact approval.
    route=next((r for r in reversed(catalogs.get("retries",[])) if set(tasks)<=set(r["tasks"])),None)
    if not route:
        rpc("failedVideos",taskIDs=tasks)
        raise RuntimeError("当前视频渠道未受理，已完成的片段已保留。可选择可用渠道继续。")
    catalog=catalogs["video"]
    retry=[]
    saved={k:r["material"] for k,r in receipts.items() if r["status"]=="succeeded"}
    next_tag=tag+"-route"
    if (cache/(next_tag+".build.json")).exists():
        retry=load(cache/(next_tag+".orders.json"))
    else:
        if route["model"]!=catalog["model_name"]:
            raise ValueError("继续制作的渠道与选择不符")
        for o in orders:
            if o["id"] in saved:
                continue
            params=o["params"]
            try:
                limits=Limits.read({"ratio":params["/ratio"],"resolution":params["/resolution"]},catalog)
            except (ValueError,KeyError) as err:
                rpc("failedVideos",taskIDs=tasks)
                raise ValueError("该渠道不支持已有规格，请选择其他渠道") from err
            videos=[r for r in o["refs"] if r["role"]=="video"]
            if (params["/duration"] not in limits.durations or len(videos)!=1 or
                    not limits.min_ref<=videos[0]["durationMs"]<=limits.max_ref or len(o["refs"])-1>limits.max_images):
                rpc("failedVideos",taskIDs=tasks)
                raise ValueError("该渠道无法原样使用已有片段和参考图，请选择其他渠道")
            model=dict(o["model"],channelModelKey=route["model"],nativeVariantId=variant(catalog)["id"])
            retry.append(dict(o,model=model,retryOf=receipts.get(o["id"],{}).get("taskId","")))
    saved.update(run(next_tag,retry,catalogs))
    return saved


def run(tag, orders, catalogs, attempt=0, on_result=None):
    completed = cache / (tag+".complete.json")
    order_path=cache/(tag+".orders.json")
    status_path=cache/(tag+".status.json")
    continuing=(status_path.exists() and load(status_path).get("build",{}).get("work",{}).get("outcome")=="failed")
    if completed.exists() or (cache/(tag+".build.json")).exists():
        if not order_path.is_file():
            raise ValueError("制作订单缺失，不能更改已受理的素材")
        prior=load(order_path)
        if [(o["id"],o["refs"],o["prompt"]) for o in prior]!=[(o["id"],o["refs"],o["prompt"]) for o in orders]:
            raise ValueError("已提交的制作指令与本轮输入不一致，请复核原任务")
        if completed.exists():
            saved=load(completed)
            if on_result:
                for key,item in saved.items():
                    on_result(key,item)
            return saved
        orders=prior
    else:
        save(order_path,orders)
    build=launch(tag,*markup(orders),orders)
    receipts={}
    next_check=0
    terminal=None
    while True:
        scheduled=set()
        for f in sorted(Path("exchange").glob("*.request.json")):
            d=load(f)
            if d["id"] in receipts or {k:v for k,v in d.items() if k!="commandId"} not in orders:
                continue
            scheduled.add(d["id"])
            if f.name!=d["commandId"]+".request.json":
                raise ValueError("命令标识与文件名不一致")
            try:
                r=exchange(d,catalogs[d["kind"]])
            except RuntimeError as exc:
                if " 429:" in str(exc):
                    continue
                raise
            if r:
                receipts[d["id"]]=r
                if r["status"]=="succeeded":
                    if on_result:
                        on_result(d["id"],r["material"])
                    count=sum(1 for rec in receipts.values() if rec["status"]=="succeeded")
                    if count < len(orders):
                        progress("准备参考图" if d["kind"]=="image" else "生成视频",f"本批完成 {count}/{len(orders)}")
        if terminal or time.monotonic()>=next_check or len(receipts)==len(orders):
            status=terminal or save(cache/(tag+".status.json"),cli("status",build))["build"]
            if status["work"]["state"]=="done":
                # The Hypit build can fail before already accepted Studio tasks finish.
                # Keep collecting their original receipts, even if the build stopped.
                if scheduled-receipts.keys() or (not terminal and len(receipts)<len(orders)):
                    terminal=status
                    time.sleep(4)
                    continue
                if status["result"]["state"]!="complete" or len(receipts)!=len(orders):
                    failed=[r for r in receipts.values() if r["status"]!="succeeded"]
                    recovered=recover_audio(tag,orders,receipts,catalogs)
                    if recovered is not None:
                        return save(completed,recovered)
                    tag_next=retry_tag(tag)
                    resuming=(cache/(tag_next+".build.json")).exists()
                    if failed and (resuming or retry_batch(failed,continuing)):
                        saved={k:r["material"] for k,r in receipts.items() if r["status"]=="succeeded"}
                        # Walking a prior retry chain follows already accepted
                        # commands. Only fresh attempts consume this invocation's
                        # retry budget, otherwise Continue can never recover.
                        if not resuming and attempt>=5:
                            raise RuntimeError("模型服务暂时不可用，已保留成功素材。稍后继续制作时只重试未完成项")
                        retry=[dict(o,retryOf=receipts[o["id"]]["taskId"]) if o["id"] in receipts else o
                               for o in orders if receipts.get(o["id"],{}).get("status")!="succeeded"]
                        if not resuming:
                            progress("继续制作",f"正在重试 {len(retry)} 项")
                            if attempt:
                                time.sleep(min(10*2**(attempt-1),45))
                        saved.update(run(tag_next,retry,catalogs,attempt if resuming else attempt+1,on_result))
                        return save(completed,saved)
                    recovered=route_retry(tag,orders,receipts,catalogs)
                    if recovered is not None:
                        return save(completed,recovered)
                    raise RuntimeError("生成未完成 "+build+" "+"; ".join(r["taskId"]+" "+(r.get("error") or "") for r in failed))
                return save(completed,{k:r["material"] for k,r in receipts.items()})
            next_check=time.monotonic()+35
        time.sleep(4)


def film_worker():
    runtime=cli("runtime","status")
    if runtime["worker"]["state"]!="stopped":
        return False
    # Each project has its own isolated runtime. Do not start pending provider
    # jobs while repairing a lost local film executor.
    if runtime["builds"]!={"submitting":0,"working":1,"savingResult":0}:
        raise RuntimeError("合成运行状态不明确，请先核实原工程")
    cli("runtime","up")
    return True


def resume_film(lines):
    """Reattach to live work. Only an interrupted local render can be replaced."""
    expected="\n".join(lines+["</svml>"])
    attempt=0
    while True:
        tag="film" if not attempt else f"film-retry-{attempt}"
        record=cache/(tag+".build.json")
        if not record.exists():
            return tag,launch(tag,lines,["final.video"],[])
        if (Path(tag+".svml").read_text("utf8")!=expected
                or load(cache/(tag+".plan.json"))["providerRequestCount"]!=0
                or load("approved.json")!=[]):
            raise ValueError("原合成工程与取用区间不一致，不能继续")
        build=load(record)["build"]["id"]
        status=cli("status",build)["build"]
        if status["work"]["state"]!="done" and film_worker():
            # The coordinator distinguishes unstarted work from lost attempts.
            status=cli("status",build)["build"]
        save(cache/(tag+".status.json"),dict(build=status))
        if status["work"]["state"]!="done" or status["result"]["state"]=="complete":
            return tag,build
        if status["work"].get("outcome")!="failed":
            raise RuntimeError("原合成结果待确认 "+build)
        attempt+=1


def compose(cuts,width,height,fps,original_audio=None):
    """Cuts are (returned media, timeline start frame, end frame, offset)."""
    lines=['<?svml using="@hypit/markup@1"?>','<svml>']
    for alias,name in [('media','media'),('prep','media-operations'),('time','timeline-author'),
                       ('space','spatial'),('visual','visual-track'),('audio','audio-track'),
                       ('film','film'),('html','html-video')]:
        lines.append(f'<import as="{alias}" from="@hypit/{name}@1"/>')
    lines.extend(['<import as="styles" source="./format.svs"/>',f'<time:Clock id="clock" frame-rate="{fps}"/>',
                  f'<space:Canvas id="canvas" width="{width}" height="{height}"/>',
                  '<space:Frame id="screen" within={canvas.bounds} left="0%" top="0%" right="100%" bottom="100%"/>'])
    if original_audio:
        if not original_audio["audio"] or sha(assets/original_audio["name"])!=original_audio["sha256"]:
            raise ValueError("原片音轨不可用")
        lines.extend([f'<media:Video id="original" src="./assets/{original_audio["name"]}"/>',
                      '<prep:Normalize id="soundtrack" source={original} video="primary-moving" audio="default" span-authority="video" clock={clock}/>'])
    end=0
    for i,(m,a,b,start) in enumerate(cuts):
        if end!=a or b<=a or start<0 or sha(assets/m["name"])!=m["sha256"]:
            raise ValueError("时间线或镜头原件不一致")
        if round(m["durationMs"]*fps/1000)<start+b-a:
            raise ValueError("模型返回的实际画面长度不足，不能重复补帧")
        sound="none" if original_audio else "default"
        lines.extend([f'<media:Video id="take{i}" src="./assets/{m["name"]}"/>',
                      f'<prep:Normalize id="sync{i}" source={{take{i}}} video="primary-moving" audio="{sound}" span-authority="video" clock={{clock}}/>'])
        end=b
    lines.append(f'<time:Timeline id="program" clock={{clock}} end="{end}f">')
    for i,(_,a,b,_) in enumerate(cuts):
        lines.append(f'<time:Window id="part{i}" from="{a}f" for="{b-a}f"/>')
    lines.append('</time:Timeline>')
    for role in ('visual','audio'):
        lines.append(f'<{role}:Track id="{role}-track" timeline={{program.timeline}}>')
        if role=="audio" and original_audio:
            lines.extend(['<audio:Clip id="original-sound" source={soundtrack.media} during={program.window}>',
                          f'<audio:Map source-from="0f" source-until="{end}f"/>','</audio:Clip>','</audio:Track>'])
            continue
        for i,(m,a,b,start) in enumerate(cuts):
            key='media' if role=='visual' else 'source'
            extra=' frame={screen} z="1" fit="contain"' if role=='visual' else ''
            lines.extend([f'<{role}:Clip id="clip-{role}{i}" {key}={{sync{i}.media}} during={{program.part{i}}}{extra}>',
                          f'<{role}:Map source-from="{start}f" source-until="{start+b-a}f"/>',f'</{role}:Clip>'])
        lines.append(f'</{role}:Track>')
    lines.extend(['<film:Film id="feature" canvas={canvas.canvas} timeline={program.timeline} appearance={styles.film.stage}>',
                  '<film:Track source={visual-track.visual}/><film:Track source={audio-track.audio}/></film:Film>',
                  '<html:Video id="final" composition={feature.composition} timeline={program.timeline}/>'])
    if Path("timeline.json").exists():
        if load("timeline.json")!=[list(cut) for cut in cuts]:
            raise ValueError("不能改写已有的合成时间线")
    else:
        save("timeline.json",cuts)
    tag,build=resume_film(lines)
    next_check=time.monotonic()+20
    while True:
        status=save(cache/(tag+".status.json"),cli("status",build))["build"]
        if status["work"]["state"]=="done":
            if status["result"]["state"]!="complete":
                raise RuntimeError("合成未完成 "+build)
            break
        if time.monotonic()>=next_check:
            runtime=cli("runtime","status")
            if runtime["worker"]["state"]=="stopped":
                raise RuntimeError("合成进程已停止，请继续制作，已保留回片和剪辑")
            next_check=time.monotonic()+30
        time.sleep(4)
    if not cached("final.mp4"):
        part=assets/"final.part.mp4"
        part.unlink(missing_ok=True)
        cli("get",build,"--output","final.video","--to","./assets/final.part.mp4")
        part.replace(assets/"final.mp4")
    return assets/"final.mp4"
