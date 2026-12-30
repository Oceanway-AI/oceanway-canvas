"""One private workspace per Studio command. JSON lines over inherited pipes."""
import hashlib
import json
import os
from pathlib import Path
import subprocess
import sys
import threading
import time
import uuid

from PIL import Image

assets = Path("assets")
cache = Path("facts")


def load(path):
    return json.loads(Path(path).read_text(encoding="utf-8-sig"))


def save(path, data):
    path = Path(path)
    tmp = path.with_suffix(path.suffix + ".part")
    tmp.write_text(json.dumps(data, ensure_ascii=False, indent=2), encoding="utf8")
    tmp.replace(path)
    return data


def sha(path):
    with open(path, "rb") as source:
        return hashlib.file_digest(source, "sha256").hexdigest()


def compact(data):
    return json.dumps(data, ensure_ascii=False, separators=(",", ":"))


_bridge = threading.Lock()
_bridge_failed = False


def rpc(op, **args):
    # Exactly one request/reply on the worker's shared JSONL bridge. Hypit
    # builds and the already accepted platform tasks run outside this lock.
    global _bridge_failed
    with _bridge:
        if _bridge_failed:
            raise RuntimeError("制作连接中断，请从原任务继续")
        request=uuid.uuid4().hex
        try:
            print(compact(dict(op=op, args=args, request=request)), flush=True)
            reply = json.loads(input())
            if reply.get("request")!=request:
                raise ValueError("制作回执顺序不符")
        except (EOFError,OSError,ValueError,AttributeError) as err:
            # A later reader must never consume the reply of this call.
            _bridge_failed=True
            raise RuntimeError("制作连接中断，请从原任务继续") from err
    if "error" in reply:
        raise RuntimeError(f"{op} {reply.get('status', '')}: {reply['error']}")
    return reply["data"]


def progress(stage, detail=""):
    rpc("progress", stage=stage, detail=detail)
    print(time.strftime("%H:%M:%S"), stage, detail, file=sys.stderr, flush=True)


def probe(path):
    info = json.loads(subprocess.check_output([
        "ffprobe", "-v", "error", "-of", "json", "-show_entries",
        "stream=codec_type,width,height,duration,nb_frames,avg_frame_rate:format=duration", str(path)],
        stdin=subprocess.DEVNULL))
    v = next(s for s in info["streams"] if s["codec_type"] == "video")
    sec = float(v.get("duration", info["format"]["duration"]))
    return dict(width=v["width"], height=v["height"], durationMs=round(sec*1000),
                audio=any(s["codec_type"] == "audio" for s in info["streams"]),
                rate=v["avg_frame_rate"], count=int(v.get("nb_frames", 0)))


def cached(file, resource=None):
    path = assets / file
    if path.name != file:
        raise ValueError("Invalid media path")
    record = cache / (file + ".json")
    if record.exists() and path.is_file():
        saved = load(record)
        if (not resource or saved["resourceId"] == resource) and saved["sha256"] == sha(path):
            return saved


def describe(file):
    if file.endswith(".mp4"):
        return "video",probe(assets/file)
    with Image.open(assets/file) as im:
        return "image",dict(width=im.width,height=im.height,durationMs=0)


def adopt(file,info):
    role,meta=describe(file)
    if info["sha256"] != sha(assets/file) or info.get("kind", role) != role:
        raise ValueError("平台原件与制作素材不符：" + file)
    return save(cache/(file+".json"), dict(name=file,role=role,**info,**meta))


def upload_group(files):
    known={name:cached(name) for name in dict.fromkeys(files)}
    pending=[name for name,item in known.items() if not item]
    for pos in range(0,len(pending),4):
        names=pending[pos:pos+4]
        items=[dict(file=name,**describe(name)[1]) for name in names]
        replies=rpc("uploadGroup",items=items)
        for name,reply in zip(names,replies,strict=True):
            known[name]=adopt(name,reply)
    return [known[name] for name in files]


def media(file, resource=None):
    saved=cached(file,resource)
    if saved:
        return saved
    info = {}
    if resource:
        # A successful generation can precede availability of its original.
        # Only re-read this exact Resource, never re-submit the model command.
        for attempt in range(15):
            try:
                info = rpc("fetch", id=resource, file=file)
                break
            except RuntimeError as err:
                if attempt==14 or not str(err).startswith(("fetch 502:", "fetch 503:", "fetch 409:")):
                    raise
                if attempt==0:
                    progress("等待平台原件",file+" · "+str(err))
                time.sleep(min(2**attempt,10))
    if not resource:
        info = rpc("upload",file=file,**describe(file)[1])
    return adopt(file,info)


def bind(nodes):
    data = []
    for i, (key, m) in enumerate(nodes.items()):
        md = dict(storageKey="resource:" + m["resourceId"], status="success",
                  content="/api/resources/"+m["resourceId"]+"/file", mimeType=m["mime"],
                  naturalWidth=m["width"], naturalHeight=m["height"], bytes=(assets/m["name"]).stat().st_size)
        if m["role"] == "video":
            md.update(durationMs=m["durationMs"], hasAudio=m["audio"])
        data.append(dict(id=key, type=m["role"], title=key, metadata=md, width=320,
                         height=round(320*m["height"]/m["width"]), position=dict(x=365*(i%4), y=610*(i//4))))
    return rpc("nodes", nodes=data)


def input_versions(nodes, images, source="source"):
    return [dict(nodeId=k,version=nodes[k]["version"]) for k in [*images,source]]


class Director:
    def __init__(self, spec, nodes):
        self.spec, self.nodes = spec, nodes
        self.canvas = bind(nodes)
        self.look = ""
        self.brief = ""

    def ask(self, name, stage, instruction, views=(), start_only=False, source="source", coverage=None):
        result = cache / (name + ".pi.json")
        if result.exists():
            return load(result)
        references=["identity"]+[f"reference-{n}" for n in range(2,len(self.spec.get("images",[]))+2)]
        style_nodes=[f"style-{n}" for n in range(1,len(self.spec.get("styleImages",[]))+1)]
        if style_nodes:
            instruction = (f"另有风格参考 {compact(style_nodes)}，仅用于色调、质感和画风，不改变主体身份、服装和场景。"
                           "制作统一图时排在主体参考图之后；请保持引用顺序。\n"+instruction)
        prompt = (f"用户要求：{self.spec['prompt']}\n复刻模式：{self.spec.get('mode','按用户要求')}。风格：{self.spec.get('style','依用户要求')}。原片节点 source，用户图依次为 {compact(references)}。"
                  f"用已载入的 Hypit 指南制作。{self.brief}\n{instruction}")
        ctx = dict(stage=stage, source=source, identity="identity", look=self.look, views=list(views))
        if coverage:
            ctx.update(coverage)
        req = dict(canvasId=self.canvas, model=self.spec["director"], channelId="oceanway-platform",
                   channelModelKey=self.spec["director"], contextScope=["canvas"], focusNodeIds=[source, "identity"],
                   permissionMode="auto", pinnedSkillIds=[self.spec["skillId"]], recreation=ctx, prompt=prompt)
        req["idempotencyKey"] = str(uuid.uuid5(uuid.NAMESPACE_URL, self.canvas+name+compact(req)))
        job = cache/(name+".agent.json")
        if job.exists():
            sent=load(job)
            if sent["request"]["recreation"]!=ctx:
                raise ValueError("制作阶段的输入已改变，不能沿用旧图的观察结果")
            run = sent["run"]
        else:
            run = rpc("agent", **req)
            save(job, dict(run=run, request=req))
        if start_only:
            return
        while True:
            r = rpc("agentStatus", id=run)
            if r["status"] == "completed":
                break
            if r["status"] not in ("queued", "running", "pending"):
                raise RuntimeError(f"Pi {name} {r['status']}: {r['failure']}")
            time.sleep(4)
        directions = {}
        for event in r.get("directions") or ():
            if not event["result"].get("accepted"):
                continue
            d = json.loads(event["arguments"])
            if stage=="direct":
                pins=event["result"].get("inputVersions")
                if pins!=input_versions(self.nodes,d["images"],source):
                    raise ValueError("定稿与当前素材版本或引用顺序不一致")
                directions[d["key"]]=dict(d,inputVersions=pins,run=run)
                continue
            group=ctx.get("reviewGroup",{})
            viewed=d["key"] if group else source
            if group and viewed not in group:
                raise ValueError("回片不属于本次剪辑批次")
            versions = event["result"]["evidenceVersions"]
            if [v["nodeId"] for v in versions] != [viewed]*len(d["frames"])+d["images"]:
                raise ValueError("观察与选图顺序不一致")
            for item, ms in zip(versions,d["frames"]):
                if ms not in (item.get("requestedMs"),item.get("sampledMs")) or item.get("sourceVersion")!=self.nodes[viewed]["version"]:
                    raise ValueError("视频或观察时间已变更，须重看")
            for item in versions[len(d["frames"]):]:
                if item["viewVersion"] != self.nodes[item["nodeId"]]["version"]:
                    raise ValueError("图片已变更，须重看")
            accepted=dict(**d, versions=versions, run=run)
            pairs=group.get(viewed) or ctx.get("reviewPairs")
            if pairs:
                original=event["result"].get("originalVersions") or []
                if len(original)!=len(pairs):
                    raise ValueError("缺少原片与回片的对应观察记录")
                for v,pair in zip(original,pairs,strict=True):
                    if (v["nodeId"]!="source" or v.get("sourceVersion")!=self.nodes["source"]["version"]
                            or pair["sourceMs"] not in (v.get("requestedMs"),v.get("sampledMs"))
                            or pair["takeMs"] not in d["frames"]):
                        raise ValueError("对照的原片版本或时间点发生变化")
                accepted.update(originalVersions=original,reviewPairs=pairs)
            directions[d["key"]] = accepted
        return save(result, dict(run=run, answer=r.get("answer", ""), imageLimit=r.get("imageLimit"),
                                 observations=r.get("observations") or [],ops=list(directions.values())))
