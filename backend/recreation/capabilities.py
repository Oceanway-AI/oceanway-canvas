"""Use the published native contracts for the two local pilot adapters."""
from dataclasses import dataclass
import math
import re


def seedance_mode(name):
    match = re.fullmatch(r"seedance-2\.0(-mini)?(?:-ch[0-9]{2})?", name)
    if not match:
        raise ValueError("请选择支持视频参考的 Seedance 2.0 或 Mini")
    return "mini" if match[1] else "standard"


def variant(catalog):
    profile = catalog["media_generation_profile"]["variants"]
    name = catalog["model_name"]
    expected = "openai-image-edit"
    if catalog.get("model_type") == "video" or name.startswith("seedance-"):
        seedance_mode(name)
        expected = "modelark-video-omni"
    matches = [v for v in profile if v["native_request_variant"]["id"] == expected]
    if len(matches) != 1:
        raise ValueError(f"{name} 没有匹配的 Hypit 制作规格")
    return matches[0]


@dataclass(frozen=True)
class Limits:
    durations: tuple
    min_ref: int
    max_ref: int
    max_images: int

    @classmethod
    def read(cls, spec, catalog):
        v = variant(catalog)
        params = v["specifications_schema"]["properties"]
        for field in ("ratio", "resolution"):
            choices = params["/"+field].get("enum")
            if choices and spec[field] not in choices:
                raise ValueError("所选模型不支持 "+spec[field])
        refs = {r["field"]:r for r in v["native_reference_inputs"]}
        video = refs["reference_video"]
        durations = tuple(sorted(t for t in params["/duration"]["enum"] if 4 <= t <= 15))
        if not durations or (seedance_mode(catalog["model_name"])=="mini" and spec["resolution"] not in ("480p","720p")):
            raise ValueError("所选生成规格不支持当前复刻模型")
        max_ref = min(video["max_duration_ms"], video.get("max_total_duration_ms", math.inf), durations[-1]*1000)
        return cls(durations, video["min_duration_ms"], max_ref, min(9,refs["reference_image"]["max_items"]))

    def seconds(self, frames, fps):
        return next(t for t in self.durations if frames <= t*fps)

    def describe(self):
        return (f"生成可选秒数 {','.join(map(str,self.durations))}；"
                f"参考 {self.min_ref}–{self.max_ref} 毫秒，单次最多 {self.max_images} 张参考图")

    def reference(self, start, end, total, fps):
        required = math.ceil(self.min_ref * fps / 1000)
        if total < required or (end-start)*1000 > self.max_ref*fps:
            raise ValueError("参考片段长度不在模型支持范围内")
        first = min(start, total-required)
        return first, max(end, first+required)
