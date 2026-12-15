import json
import os
from pathlib import Path
import tempfile
import unittest
from contextlib import chdir
from unittest.mock import patch

from capabilities import Limits
import project
import studio


class ProductionTests(unittest.TestCase):
    def test_misrouted_reply_is_never_written_or_consumed_by_next_order(self):
        from io import StringIO
        with patch.object(studio,"_bridge_failed",False),patch("sys.stdout",new_callable=StringIO) as output, \
             patch("builtins.input",return_value='{"request":"previous","data":{"id":"wrong"}}'):
            with self.assertRaisesRegex(RuntimeError,"中断"):
                studio.rpc("poll",commandId="one")
            with self.assertRaisesRegex(RuntimeError,"中断"):
                studio.rpc("submit",commandId="two")
            self.assertEqual(len(output.getvalue().splitlines()),1)

    def test_poll_recovers_only_proven_duplicate_placeholder_without_submitting(self):
        import hashlib
        with tempfile.TemporaryDirectory() as tmp,chdir(tmp):
            Path("exchange").mkdir()
            for name in ("opening","pottery"):
                studio.save("exchange/hypit_"+name+".submission.json",dict(commandId="hypit_"+name,taskId="p"))
            order=dict(commandId="hypit_opening",kind="video",model=dict(channelModelKey="mini"),prompt="开头")
            current=dict(commandId="hypit_opening",id="o",status="running",model="mini")
            other=dict(commandId="hypit_pottery",id="p")
            with patch.object(project,"rpc",return_value=current):
                with self.assertRaises(RuntimeError):
                    project.exchange(order,{})
            current["promptDigest"]=hashlib.sha256(order["prompt"].encode()).hexdigest()
            with patch.object(project,"rpc",side_effect=[current,other]) as bridge:
                self.assertIsNone(project.exchange(order,{}))
                self.assertEqual([c.args[0] for c in bridge.call_args_list],["poll","poll"])
            self.assertEqual(studio.load("exchange/hypit_opening.submission.json")["taskId"],"o")
            self.assertEqual(studio.load("exchange/hypit_pottery.submission.json")["taskId"],"p")

    def test_film_review_marks_only_observed_visual_defects_at_that_occurrence(self):
        from inspection import visual_marks
        media=dict(name="repeat.mp4")
        cuts=[(media,0,90,0),(dict(name="source.mp4"),90,120,90),(media,120,210,0)]
        views=[dict(requestedMs=t) for t in (2300,3100,4250)]
        reply=dict(summary="沿用原生声音",visualIssues=[
            dict(fromMs=0,untilMs=7000,message="未作后期回填"),
            dict(fromMs=0,untilMs=1100,frameMs=1000,message="没有观察依据"),
            dict(fromMs=3000,untilMs=3200,frameMs=3100,message="原片插镜"),
            dict(fromMs=3900,untilMs=4300,frameMs=4250,message="闪回原人")])
        result=visual_marks(reply,views,cuts,30,[],7000)
        self.assertEqual([(i["segmentFromMs"],i["fromMs"],i["message"]) for i in result],
                         [(4000,4000,"闪回原人")])

    def test_admission_failure_needs_continue_and_uncharged_empty_terminal_receipts(self):
        message="平台服务：平台未接受此次生成请求。"
        receipt=dict(status="failed",kind="video",commandId="second",taskId="refused",funds="released",error=message)
        terminal=dict(executionState="failed",fundsState="released",outputs=[])
        task=dict(status="failed",id="refused",error=message,resultJson=json.dumps(terminal))
        with patch.object(project,"rpc",return_value=task):
            self.assertFalse(project.retry_batch([receipt]))
            self.assertTrue(project.retry_batch([receipt],continuing=True))
            self.assertFalse(project.retry_batch([dict(receipt,funds="reserved")],continuing=True))
        for changes in (dict(settledPoints="750"),dict(fundsState="pending"),dict(executionState="running"),
                        dict(outputs=[{}]),dict(outputs=None)):
            with patch.object(project,"rpc",return_value=dict(task,resultJson=json.dumps({**terminal,**changes}))):
                self.assertFalse(project.retry_batch([receipt],continuing=True))

    def test_mixed_image_batch_needs_continue_and_confirmed_timeout_failure(self):
        timeout=dict(status="failed",kind="image",commandId="a",taskId="first",funds="released",
                     error="请求失败：等待模型服务响应超时，请求未能正常完成。")
        unavailable=dict(timeout,commandId="b",taskId="second",error="模型服务：模型供应服务暂不可用。")
        batch=[unavailable,timeout]
        terminal=dict(executionState="failed",fundsState="released",outputs=[])
        tasks={r["commandId"]:dict(id=r["taskId"],status="failed",error=r["error"],resultJson=json.dumps(terminal))
               for r in batch}
        with patch.object(project,"rpc",side_effect=lambda op,commandId:tasks[commandId]):
            self.assertFalse(project.retry_batch(batch))
            self.assertTrue(project.retry_batch(batch,continuing=True))
            self.assertFalse(project.retry_batch([dict(timeout,funds="reserved")],continuing=True))
            original=tasks["a"]
            for change in (dict(id="other"),dict(status="running"),dict(error="结果待确认")):
                tasks["a"]={**original,**change}
                self.assertFalse(project.retry_batch(batch,continuing=True))
            for change in (dict(executionState="running"),dict(fundsState="pending"),dict(settledPoints="25"),
                           dict(outputs=None),dict(outputs=[{}]),dict(images=[{}]),dict(video={"id":"saved"})):
                tasks["a"]=dict(original,resultJson=json.dumps({**terminal,**change}))
                self.assertFalse(project.retry_batch(batch,continuing=True))

    def test_invalid_bridge_does_not_propagate_and_bad_offsets_do_not_change_selection(self):
        from schedule import boundary
        from types import SimpleNamespace
        with tempfile.TemporaryDirectory() as tmp,chdir(tmp):
            studio.cache.mkdir()
            item=dict(name="take.mp4",version="v1")
            op=dict(key="take",bridgeMs=4000,frames=[4000],offsetFrames=15,
                    versions=[dict(nodeId="take",sourceVersion="v1",requestedMs=4000)])
            chosen=(item,90,210,15)
            for difference,issues in [({},[dict(fromMs=6500,untilMs=6600)]),
                (dict(offsetFrames=16),[]),(dict(frames=[4010]),[]),
                (dict(bridgeMs=4500,frames=[4500]),[]),(dict(versions=[]),[])]:
                studio.save("facts/edit-take.pi.json",dict(ops=[{**op,**difference}]))
                self.assertIsNone(boundary(SimpleNamespace(fps=30),chosen,issues))

    def test_group_review_maps_each_original_to_its_own_take_and_offset(self):
        from types import SimpleNamespace
        import edit
        with tempfile.TemporaryDirectory() as tmp,chdir(tmp):
            studio.cache.mkdir()
            calls=[]
            def ask(name,stage,note,views,source,coverage):
                calls.append(source)
                ops=[]
                for key,pairs in coverage["reviewGroup"].items():
                    frames=[p["takeMs"] for p in pairs]
                    ops.append(dict(action="select",key=key,frames=frames,reviewPairs=pairs,offsetFrames=3,
                                    originalVersions=[dict(sourceVersion="original") for _ in pairs],
                                    versions=[dict(sourceVersion=key) for _ in pairs]+[dict(viewVersion="look")]))
                return dict(run="batch",ops=list(reversed(ops)))
            pi=SimpleNamespace(nodes={"source":dict(version="original"),"look":dict(version="look")},
                               look="look",ask=ask,image_limit=16)
            m=lambda key:dict(name=key+".mp4",version=key,durationMs=4000)
            cuts=[(m("first"),0,90,0),(m("second"),90,180,0)]
            with patch("inspection.bind",return_value="private"),patch.object(studio,"rpc",return_value="private"):
                done=edit.review(pi,dict(shots=[],cuts=[]),cuts,30,[])
            self.assertEqual(len(calls),1)
            self.assertEqual([x[3] for x in done],[3,3])
            self.assertEqual(studio.load("facts/edit-second.pi.json")["ops"][0]["reviewPairs"][0],
                             {"sourceMs":3000,"takeMs":0})

    def test_flashback_reuses_selected_span_not_untrimmed_original(self):
        from schedule import reused
        existing={1:[(dict(name="take1-0.mp4"),0,90,8)]}
        g=dict(fromMs=4000,untilMs=4500,reuseFromMs=1000)
        self.assertEqual(reused(g,existing,30)[1:],(120,135,38))
        with self.assertRaises(ValueError):
            reused(dict(g,reuseFromMs=2800),existing,30)
        with self.assertRaises(ValueError):
            reused(g,{1:[(dict(name="source.mp4"),0,90,8)]},30)

    def test_browser_audio_tail_preserves_full_source_but_not_invalid_trim(self):
        import worker
        original=dict(durationMs=47967,resourceId="original")
        ref=dict(resourceId="original",trimStartMs=0,trimEndMs=48063)
        spec=dict(snapshot=dict(referenceVideo=ref),source="original")
        with patch.object(worker,"media",return_value=original) as get, \
                patch.object(worker.subprocess,"check_output",return_value=b"48.062993\n"):
            self.assertIs(worker.prepare_source(spec),original)
            get.assert_called_with("source.mp4","original")
            for start,end in ((0,48016),(0,48100),(47988,48063)):
                ref.update(trimStartMs=start,trimEndMs=end)
                with self.assertRaisesRegex(ValueError,"参考范围"):
                    worker.prepare_source(spec)

    def test_old_drafts_cannot_drive_new_video_but_an_accepted_order_keeps_its_edit(self):
        import produce
        with tempfile.TemporaryDirectory() as work,chdir(work):
            Path("facts").mkdir()
            op=dict(action="take",fromMs=1200,untilMs=3000,referenceFromMs=1000,prompt="original",continuity="consistent")
            studio.save("facts/review1-0.pi.json",dict(run="paid",ops=[op]))
            studio.save("facts/review1-1.pi.json",dict(run="discarded",ops=[dict(op,prompt="unused")]))
            order=dict(id="take1-0",run="paid",prompt="original\nconsistent")
            studio.save("facts/movies2.orders.json",[order])
            self.assertIsNone(produce.accepted_takes(1))
            studio.save("facts/movies2.build.json",dict(build=dict(id="original")))
            self.assertEqual(produce.accepted_takes(1),([op],{"take1-0":order}))
            studio.save("facts/movies2.orders.json",[dict(order,prompt="other")])
            with self.assertRaisesRegex(ValueError,"原定稿"):
                produce.accepted_takes(1)

    def test_reuse_similar_view_does_not_schedule_a_new_image_or_a_review(self):
        from types import SimpleNamespace
        import produce
        with tempfile.TemporaryDirectory() as work,chdir(work):
            Path("facts").mkdir()
            camera=dict(id="side",version="v",ms=750,note="从右侧横穿")
            group=[dict(fromMs=3000,untilMs=6000,shots=[dict(fromMs=3000,untilMs=6000,target=True)])]
            stages=[]
            def ask(name,stage,instruction,views=(),**kwargs):
                stages.append(stage)
                if stage=="views":
                    self.assertIn("从右侧横穿",instruction)
                    return dict(ops=[])
                self.assertEqual(views,["side"])
                return dict(ops=[dict(action="take",fromMs=3000)])
            pi=SimpleNamespace(spec={},nodes={"source":{"durationMs":6000}},fps=30,shots=group[0]["shots"],
                               cameras={750:camera},look="shared",ask=ask)
            with patch.object(produce.Limits,"read",return_value=Limits((4,),2000,15000,9)),patch.object(produce,"progress"), \
                 patch.object(project,"run",side_effect=AssertionError("duplicate order")):
                produce.direct(pi,2,group,{"video":{}},(720,1280))
            self.assertEqual(stages,["views","direct"])

    def test_interrupted_legacy_render_skips_catalog_and_keeps_the_issue(self):
        import worker, edit
        with tempfile.TemporaryDirectory() as work, chdir(work):
            Path("facts").mkdir()
            Path("assets").mkdir()
            studio.save("intent.json",dict(commandId="recover",source="s",ratio="9:16"))
            studio.save("run.json",dict(id="recover",muted=True))
            for name,rid in (("source.mp4","s"),("take1-0.mp4","out")):
                path=Path("assets")/name
                path.write_bytes(rid.encode())
                item=studio.save("facts/"+name+".json",dict(name=name,resourceId=rid,rate="30/1",
                                  sha256=studio.sha(path),durationMs=6500 if rid=="s" else 7042))
            studio.save("timeline.json",[[item,0,195,3]])
            studio.save("facts/film.build.json",dict(build=dict(id="interrupted")))
            studio.save("facts/edit-take1-0.pi.json",dict(ops=[dict(action="select",key="take1-0",
                offsetFrames=3,frames=[100,3200],issue="原人物短暂出现",issueFromMs=100,issueUntilMs=300)]))
            with patch.object(worker,"rpc",side_effect=AssertionError("unexpected catalog")),\
                    patch.object(worker,"Director",side_effect=AssertionError("unexpected Pi")),\
                    patch.object(project,"setup"),patch.object(edit,"deliver") as deliver:
                worker.main()
                source,cuts,size,fps,issues,restore=deliver.call_args.args
                self.assertEqual((restore,issues[0]["fromMs"],cuts[0][3]),(True,100,3))
                studio.save("facts/delivery.json",edit.render_receipt(source,cuts,size,fps,issues,restore))
                worker.main()
                studio.save("timeline.json",[[item,0,195,0]])
                with self.assertRaisesRegex(ValueError,"时间线"):
                    worker.main()
                self.assertEqual(deliver.call_count,2)

    def test_only_failed_local_render_can_be_replaced(self):
        with tempfile.TemporaryDirectory() as work, chdir(work):
            Path("facts").mkdir()
            studio.save("approved.json",[])
            studio.save("facts/film.build.json",dict(build=dict(id="old")))
            studio.save("facts/film.plan.json",dict(providerRequestCount=0))
            Path("film.svml").write_text("<svml>\n</svml>",encoding="utf8")
            active=dict(build=dict(work=dict(state="working"),result=dict(state="open")))
            lost=dict(build=dict(work=dict(state="done",outcome="failed"),result=dict(state="failed")))
            runtime=dict(worker=dict(state="stopped"),builds=dict(submitting=0,working=1,savingResult=0))
            with patch.object(project,"launch",return_value="new") as launch:
                with patch.object(project,"cli",side_effect=[active,runtime,{},lost]):
                    self.assertEqual(project.resume_film(["<svml>"]),("film-retry-1","new"))
                launch.assert_called_once_with("film-retry-1",["<svml>"],["final.video"],[])
                with patch.object(project,"cli",return_value=dict(build=dict(work=dict(state="done"),
                                  result=dict(state="complete")))):
                    self.assertEqual(project.resume_film(["<svml>"]),("film","old"))
                studio.save("approved.json",[{"kind":"video"}])
                with self.assertRaisesRegex(ValueError,"原合成工程"):
                    project.resume_film(["<svml>"])
                self.assertEqual(launch.call_count,1)

    def test_return_review_uses_absolute_source_and_relative_take_time(self):
        from edit import review_pairs
        shots=[dict(target=True,at=10500),dict(target=True,at=13000)]
        result=review_pairs(shots,300,330,6,30)
        self.assertEqual(result,[{"sourceMs":10000,"takeMs":200},{"sourceMs":10500,"takeMs":700},
                                 {"sourceMs":10967,"takeMs":1167}])
        self.assertEqual(review_pairs([],300,301,0,30),[{"sourceMs":10000,"takeMs":0}])

    def test_mini_continuation_reuses_paid_media_and_keeps_ordered_inputs(self):
        name="seedance-2.0-mini-ch04"
        refs=[dict(role="image",name=img,personReference=True,resourceId=img) for img in ("look.png","view.png")]
        refs.append(dict(role="video",name="motion.mp4",durationMs=2000,personReference=True,audio=True,resourceId="motion"))
        order=dict(id="redo",kind="video",model={"channelModelKey":"seedance-2.0-ch04"},refs=refs,
                   params={"/duration":4,"/ratio":"9:16","/resolution":"720p"},prompt="@image1 @image2 @video1")
        received=dict(kept=dict(status="succeeded",material={"resourceId":"paid"}),
                      redo=dict(status="failed",kind="video",taskId="latest",error="模型供应服务配置异常"))
        route=dict(tasks=["latest"],model=name)
        catalog=dict(model_name=name,price_version="new",capability_revision=2,connection_revision=3)
        with patch.object(project,"released_without_output",return_value=True),patch.object(project,"rpc"),\
             patch("capabilities.variant",return_value={"id":"omni-mini"}),\
             patch.object(Limits,"read",return_value=Limits((4,9),2000,15000,9)),\
             patch.object(project,"run",return_value={"redo":{"resourceId":"new"}}) as submit:
            args=("movies-recover",[dict(id="kept"),order],received)
            with self.assertRaises(RuntimeError):
                project.route_retry(*args,{"video":catalog,"retries":[dict(route,tasks=["old"])]})
            submit.assert_not_called()
            result=project.route_retry(*args,{"video":catalog,"retries":[route]})
            self.assertEqual(result,{"kept":{"resourceId":"paid"},"redo":{"resourceId":"new"}})
            [new]=submit.call_args.args[1]
            self.assertEqual(new,dict(order,retryOf="latest",model=dict(channelModelKey=name,nativeVariantId="omni-mini")))
            lines,_=project.markup([new])
            self.assertIn('model="mini"',"\n".join(lines))
            task=project.task_input(dict(new,commandId="fresh"),catalog)
            self.assertEqual(task["model"],name)
            self.assertEqual(task["input"]["referenceVideos"],[dict(storageKey="resource:motion")])
            self.assertEqual([r["storageKey"] for r in task["input"]["referenceImages"]],["resource:look.png","resource:view.png"])

    def test_revision_preserves_other_frames_and_original_offsets(self):
        from edit import splice
        old=({"name":"mixed.mp4"},204,333,9)
        new={"name":"revision.mp4"}
        self.assertEqual(splice(old,new,280,333,0),[(old[0],204,280,9),(new,280,333,0)])
        self.assertEqual(splice(old,new,240,276,6),[(old[0],204,240,9),(new,240,276,6),(old[0],276,333,81)])
        with self.assertRaises(ValueError):
            splice(old,new,180,300,0)

    def test_survey_requires_clear_source_frame_and_full_overview(self):
        from worker import surveyed
        from types import SimpleNamespace
        pi=SimpleNamespace(nodes={"identity":{"version":"person"},"source":{"version":"source1"}})
        records=[dict(nodeId="identity",viewVersion="person"),
                 dict(nodeId="source",sourceVersion="source1",videoOverview=True,untilMs=9000)]
        result=dict(observations=records)
        self.assertFalse(surveyed(pi,result,9000))
        records.append(dict(nodeId="source",sourceVersion="source1",requestedMs=0))
        self.assertTrue(surveyed(pi,result,9000))
        records.append(dict(nodeId="source",sourceVersion="source1",videoOverview=True,fromMs=10000,untilMs=15000))
        self.assertFalse(surveyed(pi,result,15000))
        records[-1]["fromMs"]=9000
        self.assertTrue(surveyed(pi,result,15000))
        records[2]["sourceVersion"]="changed"
        self.assertFalse(surveyed(pi,result,15000))

    def test_audio_retry_requires_user_choice_and_only_changes_failed_take(self):
        good = dict(id="ok",kind="video")
        bad = dict(id="bad",kind="video",refs=[dict(audio=True,role="video")])
        failed = dict(status="failed",taskId="old",commandId="cmd",kind="video",error="生成音频版权审核失败")
        receipts = {"bad":failed,"ok":dict(status="succeeded",material={"resourceId":"saved"})}
        with patch.object(project,"released_without_output",return_value=True),\
             patch.object(project,"rpc",return_value=False) as rpc,\
             patch.object(project,"progress"),patch.object(project,"muted_order",return_value=dict(id="bad",withoutAudio=True)) as mute,\
             patch.object(project,"run",return_value={"bad":{"resourceId":"new"}}) as submit:
            for error in ("视频版权审核未通过","音频解码失败","服务器暂不可用"):
                self.assertIsNone(project.recover_audio("movies",[good,bad],dict(receipts,bad=dict(failed,error=error)),{}))
            rpc.assert_not_called()
            with self.assertRaisesRegex(RuntimeError,"音频版权"):
                project.recover_audio("movies",[good,bad],receipts,{})
            rpc.assert_called_once_with("audioDecision",taskIDs=["old"])
            mute.assert_not_called()
            submit.assert_not_called()
            rpc.return_value=True
            result=project.recover_audio("movies",[good,bad],receipts,{})
            mute.assert_called_once_with(bad,"old")
            submit.assert_called_once_with("movies-audio",[dict(id="bad",withoutAudio=True)],{})
            self.assertEqual(result,{"ok":{"resourceId":"saved"},"bad":{"resourceId":"new"}})
            self.assertIsNone(project.recover_audio("movies",[good,dict(bad,withoutAudio=True)],receipts,{}))

    def test_visible_issue_uses_final_timeline_not_model_window(self):
        from edit import select_window
        direction=dict(action="select",key="table",offsetFrames=15,frames=[600,1400],
                       issue="原人物",issueFromMs=3375,issueUntilMs=4042)
        offset, issue = select_window(direction,"table",204,333,150,30)
        self.assertEqual((offset,issue["fromMs"],issue["untilMs"]),(15,10175,10842))
        for bad in (dict(frames=[0]),dict(offsetFrames=22),dict(issueUntilMs=4301)):
            with self.assertRaises(ValueError):
                select_window(dict(direction,**bad),"table",204,333,150,30)

    def test_original_scene_resource_reused_without_repainting_or_inspection(self):
        from types import SimpleNamespace
        from PIL import Image
        import produce
        with tempfile.TemporaryDirectory() as work,chdir(work):
            Path("facts").mkdir()
            Path("assets").mkdir()
            frame={"role":"image","name":"frame-80.png","resourceId":"frame"}
            look={"role":"image","name":"look.png","resourceId":"look","version":"shared"}
            pi=SimpleNamespace(nodes={"source":{"version":"movie"},"look":look},look="look")
            spec=dict(action="view",key="side",run="pi",frames=[80],images=["look"],evidence="广场侧身",
                      prompt="在 @image1 原帧按 @image2 换装并保留广场和路人",
                      versions=[dict(nodeId="source",requestedMs=80,sourceVersion="movie"),dict(nodeId="look",viewVersion="shared")])
            name="im-v1-side"
            path=Path("assets",name+".png")
            Image.new("RGB",(32,48),"green").save(path)
            item=dict(role="image",name=path.name,resourceId="original",version="scene",sha256=studio.sha(path))
            args=(pi,"v1",[spec],{"image":{"model_name":"image"}},(720,1280))
            with patch.object(produce,"frame_file",return_value="frame-80.png"),patch.object(produce,"upload_group",return_value=[frame]), \
                 patch.object(produce,"variant",return_value={"id":"edit","defaults":{}}),patch.object(produce,"bind"), \
                 patch.object(project,"launch",side_effect=AssertionError("unexpected paid build")):
                order=produce.order(dict(spec,key=name),"image",[frame,look],{"/size":"720x1280"},args[3])
                studio.save("facts/v1.orders.json",[order])
                studio.save("facts/v1.complete.json",{name:item})
                pi.nodes[name]={"resourceId":"old"}
                self.assertEqual(produce.prepare_images(*args),[dict(id="scene-"+name,ms=80,note="广场侧身",version="scene")])
                self.assertEqual(pi.nodes["scene-"+name],item)
                self.assertEqual(pi.nodes[name]["resourceId"],"old")
                self.assertEqual(list(Path("assets").iterdir()),[path])
                path.write_bytes(b"changed")
                with self.assertRaisesRegex(ValueError,"回执"):
                    produce.prepare_images(*args)
                spec["versions"][0]["sourceVersion"]="other"
                with self.assertRaisesRegex(ValueError,"版本"):
                    produce.prepare_images(*args)

    def test_direct_uses_receipts_without_visual_events(self):
        with tempfile.TemporaryDirectory() as tmp,chdir(tmp),patch.object(studio,"bind",return_value="canvas"):
            Path("facts").mkdir()
            nodes={k:{"version":v} for k,v in (("source","s"),("look","u"),("side","a"))}
            pi=studio.Director(dict(prompt="换装",director="pi",skillId="hypit"),nodes)
            pi.look="look"
            op=dict(action="take",key="dance",images=["look","side"],frames=[])
            versions=[dict(nodeId=k,version=v) for k,v in (("look","u"),("side","a"),("source","s"))]
            result=dict(accepted=True,inputVersions=versions)
            event=dict(result=result,arguments=json.dumps(op))
            with patch.object(studio,"rpc",side_effect=["run",dict(status="completed",directions=[event])]):
                reply=pi.ask("direct-v17-1","direct","定稿",["side"])
            self.assertEqual(reply["ops"][0]["inputVersions"],versions)
            nodes["side"]["version"]="changed"
            with patch.object(studio,"rpc",side_effect=["run2",dict(status="completed",directions=[event])]),self.assertRaisesRegex(ValueError,"版本"):
                pi.ask("direct-v17-2","direct","定稿",["side"])

    def test_take_pins_shared_look_scene_originals_and_source_audio(self):
        from types import SimpleNamespace
        import produce
        with tempfile.TemporaryDirectory() as tmp,patch.object(produce,"assets",Path(tmp)):
            nodes={}
            for k in ("side","locked","front","source"):
                path=Path(tmp)/k
                path.write_bytes(k.encode())
                nodes[k]=dict(name=k,version=k+"-v1",sha256=studio.sha(path),resourceId=k,role="image")
            nodes["source"].update(role="video",durationMs=4000,audio=True)
            pi=SimpleNamespace(spec=dict(ratio="9:16",resolution="720p"),nodes=nodes,look="locked",
                               cameras={200:dict(id="side",ms=200,version="side-v1"),1500:dict(id="front",ms=1500,version="front-v1")})
            d=dict(run="direct",fromMs=0,untilMs=4000,referenceFromMs=0,referenceUntilMs=4000,
                   target=True,images=["locked","side","front"],continuity="全程保持角色与服装一致，配角不变",
                   prompt="@image1 身份、服饰，@image2 侧面站位，@image3 正面构图，@video1 节奏动作机位背景与原声",personReferences=[True]*4)
            d["inputVersions"]=studio.input_versions(nodes,d["images"])
            def build(op):
                return produce.video_order(pi,op,{"video":{"model_name":"seedance-2.0-mini-ch04"}},(720,1280),"take",30)
            with patch.object(produce.Limits,"read",return_value=Limits((4,),2000,15000,9)), \
                 patch.object(produce,"variant",return_value=dict(id="omni")),patch.object(produce,"clip",return_value=nodes["source"]) as clip:
                order,_=build(d)
                self.assertEqual([r["resourceId"] for r in order["refs"]],["locked","side","front","source"])
                self.assertEqual([item["ms"] for item in order["cameraSources"]],[200,1500])
                for changes in (dict(images=["side","front","locked"]),dict(images=["locked"]),
                                dict(images=["locked","front","side"]),dict(inputVersions=[]),dict(continuity=""),
                                dict(prompt=d["prompt"]+" @image4"),dict(prompt="@image1 @image2 @video1")):
                    with self.assertRaises(ValueError):
                        build(dict(d,**changes))
                clip.return_value=dict(nodes["source"],audio=False)
                with self.assertRaisesRegex(ValueError,"音轨"):
                    build(d)
                clip.return_value=nodes["source"]
                (Path(tmp)/"side").write_bytes(b"different")
                with self.assertRaisesRegex(ValueError,"原件"):
                    build(d)

    def test_redo_reuses_bound_angles_and_rejects_a_different_image_version(self):
        from types import SimpleNamespace
        from edit import reuse_cameras
        with tempfile.TemporaryDirectory() as tmp,chdir(tmp):
            for folder in ("facts","assets","parent/assets"):
                Path(folder).mkdir(parents=True)
            path=Path("parent/assets/turn.png")
            path.write_bytes(b"original scene")
            look=dict(resourceId="look",version="u",sha256="original")
            ref=dict(role="image",name=path.name,version="camera",resourceId="turn",sha256=studio.sha(path))
            camera=dict(id="scene-turn",version="camera",ms=1200,note="左侧转身，前景遮住一只手")
            order=dict(refs=[dict(look,role="image"),ref,dict(role="video")],cameraSources=[camera])
            pi=SimpleNamespace(cameras={},nodes={})
            with patch.object(studio,"rpc",side_effect=AssertionError("unexpected RPC")):
                reuse_cameras(pi,Path("parent"),order,dict(look=look))
                self.assertEqual(pi.cameras,{1200:camera})
                self.assertEqual(pi.nodes["scene-turn"],ref)
                self.assertEqual(studio.sha("assets/turn.png"),ref["sha256"])
                pi=SimpleNamespace(cameras={},nodes={})
                with self.assertRaisesRegex(ValueError,"原作品"):
                    reuse_cameras(pi,Path("parent"),dict(order,cameraSources=[dict(camera,version="other")]),dict(look=look))

    def test_change_in_vision_budget_does_not_change_directors_cuts(self):
        import produce
        cuts=[dict(fromMs=a,untilMs=b,continues=c) for a,b,c in ((0,1300,False),(1300,6800,False),(6800,9000,True))]
        shots=[dict(fromMs=c["fromMs"],untilMs=c["untilMs"],target=True) for c in cuts]
        for budget in (2,16):
            groups=list(produce.windows(dict(cuts=cuts,shots=shots),budget))
            self.assertEqual([[s["fromMs"] for s in g] for g in groups],
                             [[0],[1300],[6800]] if budget==2 else [[0,1300],[6800]])

    def test_same_identity_does_not_authorize_another_look(self):
        import produce
        with tempfile.TemporaryDirectory() as work, patch.object(produce,"cache",Path(work)), patch.object(produce,"assets",Path(work)):
            path=Path(work)/"coat.png"
            path.write_bytes(b"approved image")
            identity=dict(resourceId="person",sha256="same",version="id-version")
            look=dict(resourceId="approved",sha256=studio.sha(path),version="approved-version",role="image",name=path.name)
            changed=dict(look,resourceId="regenerated",version="other")
            binding=produce.pin_appearance(identity,look)
            self.assertEqual(binding,produce.pin_appearance(identity,look))
            def take(ref):
                return {"refs":[ref,{"role":"image"},{"role":"video"}]}
            produce.verify_appearance(binding,[take(look),{"refs":[{"role":"video"}]}])
            with self.assertRaises(ValueError):
                produce.pin_appearance(identity,changed)
            with self.assertRaises(ValueError):
                produce.verify_appearance(binding,[take(look),take(changed)])
            path.write_bytes(b"other image")
            with self.assertRaises(ValueError):
                produce.verify_appearance(binding,[take(look)])

    def test_flash_cuts_share_only_the_same_window_and_resume_without_new_uploads(self):
        import produce
        source=dict(name="source.mp4",durationMs=6000,width=720,height=1280,audio=True,sha256="source")
        def take(start,end,lo):
            return dict(action="take",fromMs=start,untilMs=end,referenceFromMs=lo,referenceUntilMs=lo+2000)
        directions=[take(0,167,0),dict(action="keep"),take(733,867,0),take(1167,1300,0),take(1433,2667,1433)]
        calls=[]
        def upload(op,items):
            self.assertEqual(op,"uploadGroup")
            calls.append(len(items))
            return [dict(resourceId="id-"+i["file"],sha256=studio.sha(studio.assets/i["file"])) for i in items]
        def encode(src,dst,*args):
            dst.write_bytes(args[args.index("-vf")+1].encode())
        def prepare():
            return produce.prepare_motions(source,directions,1,30,(720,1280),Limits((4,),2000,15000,9))
        meta=dict(count=60,audio=True,width=720,height=1280,durationMs=2000)
        with tempfile.TemporaryDirectory() as tmp,chdir(tmp),patch.object(produce,"ffmpeg",side_effect=encode), \
                patch.object(produce,"probe",return_value=meta),patch.object(studio,"probe",return_value=meta), \
                patch.object(studio,"rpc",side_effect=upload):
            studio.assets.mkdir()
            studio.cache.mkdir()
            clips=prepare()
            self.assertEqual(calls,[2])
            self.assertNotIn("take1-1",clips)
            self.assertEqual(clips["take1-0"],clips["take1-2"])
            self.assertEqual(clips["take1-0"],clips["take1-3"])
            self.assertNotEqual(clips["take1-0"]["sha256"],clips["take1-4"]["sha256"])
            self.assertEqual(prepare(),clips)
            # Older jobs assigned distinct IDs to identical files. A resume must keep them.
            legacy=produce.clip_file(source,0,60,30,(720,1280),"motion-take1-2")
            studio.adopt(legacy,dict(resourceId="prior-paid-input",sha256=studio.sha(studio.assets/legacy)))
            self.assertEqual(prepare()["take1-2"]["resourceId"],"prior-paid-input")
            self.assertEqual(calls,[2])

    def test_reference_cache_rejects_other_window_of_same_length(self):
        from contextlib import chdir
        import produce
        src=dict(name="source.mp4",sha256="locked-source",durationMs=60000,width=720,height=1280,audio=True)
        def encode(path,out,*args):
            out.write_bytes(b"same-time-slice")
        with tempfile.TemporaryDirectory() as tmp,chdir(tmp),patch.object(produce,"ffmpeg",side_effect=encode) as encode_call,\
             patch.object(produce,"media",return_value="video"),patch.object(produce,"probe",return_value=dict(count=195,audio=True)):
            Path("assets").mkdir()
            Path("facts").mkdir()
            args=src,705,900,30,(720,1280),"motion"
            for _ in range(2):
                self.assertEqual(produce.clip(*args),"video")
            with self.assertRaisesRegex(ValueError,"不同时段|不同原片"):
                produce.clip(src,900,1095,30,(720,1280),"motion")
            Path("assets/motion.mp4").write_bytes(b"another-time-slice")
            with self.assertRaisesRegex(ValueError,"回执"):
                produce.clip(*args)
            encode_call.assert_called_once()

    def test_short_tail_is_backed_by_real_reference_and_trimmed(self):
        bounds = Limits((4, 6, 8), 2000, 8000, 5)
        # A final 0.8 s at 30 fps: use 2 s of actual motion with a 1.2 s offset.
        a, b = bounds.reference(1326, 1350, 1350, 30)
        self.assertEqual((a, b, 1326-a, bounds.seconds(b-a,30)),(1290,1350,36,4))
        self.assertEqual(bounds.seconds(125,30),6)
        with self.assertRaises(ValueError):
            bounds.reference(0,241,1350,30)

    def test_no_retry_for_uncertain_or_charged_result(self):
        receipt = dict(commandId="previous",taskId="t1",kind="video",status="failed",error="连接模型服务失败")
        for raw in [{"fundsState":"held"}, {"fundsState":"released","settledPoints":"25"},
                    {"fundsState":"released","outputs":[{"resourceId":"saved"}]}]:
            with patch.object(project,"rpc",return_value=dict(id="t1",status="failed",resultJson=json.dumps(raw))):
                self.assertFalse(project.retry_batch([receipt]))
        with patch.object(project,"rpc") as poll:
            self.assertFalse(project.retry_batch([dict(receipt,error="音频版权审核失败")]))
            poll.assert_not_called()

    def test_lost_capture_requires_explicit_resume_and_exact_confirmed_receipt(self):
        failed=dict(status="failed",kind="image",taskId="lost",commandId="cmd",error="原结果获取或暂存失败")
        task=dict(status="failed",id="lost",resultJson='{"fundsState":"released","outputs":[]}')
        for disposition,message in (("blocked","已暂停补做"),("confirm","重新生成缺失项")):
            with patch.object(project,"rpc",return_value=dict(task,capture=disposition)) as rpc:
                with self.assertRaisesRegex(RuntimeError,message):
                    project.retry_batch([failed])
                rpc.assert_called_with("failedCaptures",taskIDs=["lost"])
        for changes in ({"id":"other"},{"status":"running"},{"resultJson":'{"fundsState":"reserved"}'},
                        {"resultJson":'{"fundsState":"released","images":[{}]}'}):
            with patch.object(project,"rpc",return_value={**task,"capture":"approved",**changes}):
                self.assertFalse(project.retry_batch([failed]))
        with patch.object(project,"rpc",return_value=dict(task,capture="approved")):
            self.assertTrue(project.retry_batch([failed]))
            self.assertFalse(project.released_without_output(failed))

    def test_long_retry_chain_retains_old_build_identity_then_uses_short_names(self):
        with tempfile.TemporaryDirectory() as work,patch.object(project,"cache",Path(work)):
            tag="look"+"-recover"*12
            old=tag+"-recover"
            (Path(work)/(old+".build.json")).touch()
            self.assertEqual(project.retry_tag(tag),old)
            seen=set()
            for _ in range(50):
                old=project.retry_tag(old)
                self.assertLessEqual(len(old),96)
                self.assertNotIn(old,seen)
                seen.add(old)

    def test_explicit_continue_after_outage_only_retries_the_last_released_failure(self):
        from contextlib import chdir
        with tempfile.TemporaryDirectory() as tmp,chdir(tmp):
            Path("exchange").mkdir()
            Path("facts").mkdir()
            created=[]
            def launch(tag,lines,goals,orders):
                if not Path("facts",tag+".build.json").exists():
                    created.append(orders[0].get("retryOf"))
                    studio.save(Path("facts",tag+".build.json"),{})
                    studio.save("exchange/"+tag+".request.json",dict(orders[0],commandId=tag))
                return tag
            def exchange(o,_):
                key=o["commandId"]
                if key.count("-recover")==6:
                    return dict(status="succeeded",material={"resourceId":"white"})
                return dict(status="failed",taskId=key,kind="image",commandId=key,error="连接模型服务失败")
            def status(_,tag):
                return {"build":{"work":{"state":"done"},"result":{"state":"complete" if tag.count("-recover")==6 else "failed"}}}
            order=dict(id="im-white",kind="image",refs=[],params={"/size":"720x1280"},prompt="纯白背景")
            with patch.object(project.time,"sleep"),patch.object(project,"launch",launch),patch.object(project,"exchange",exchange),\
                 patch.object(project,"cli",status),patch.object(project,"progress"),patch.object(project,"released_outage",return_value=True):
                with self.assertRaisesRegex(RuntimeError,"稍后继续"):
                    project.run("white",[order],{"image":{}})
                self.assertEqual(len(created),6)
                self.assertEqual(project.run("white",[order],{"image":{}})["im-white"]["resourceId"],"white")
                self.assertEqual(created,[None]+["white"+"-recover"*i for i in range(6)])

    def test_interrupted_batch_recovers_only_failed_item_once(self):
        before = os.getcwd()
        with tempfile.TemporaryDirectory() as work:
            os.chdir(work)
            try:
                Path("exchange").mkdir()
                Path("facts").mkdir()
                attempts=[]
                polls=[]
                def build(tag,lines,goals,orders):
                    for order in orders:
                        key = order["id"]+("-2" if "retryOf" in order else "")
                        attempts.append(key)
                        studio.save("exchange/"+key+".request.json",dict(order,commandId=key))
                    return tag
                def exchange(order,catalog):
                    polls.append(order["commandId"])
                    if order["commandId"]=="first" and polls.count("first")==1:
                        return None  # The accepted sibling outlives the original Hypit build.
                    if order["commandId"]=="second":
                        return dict(status="failed",taskId="b",kind="image",commandId="second",error="连接模型服务失败")
                    return dict(status="succeeded",material={"resourceId":order["commandId"]})
                def status(_,tag):
                    return {"build":{"work":{"state":"done"},"result":{"state":"failed" if tag=="batch" else "complete"}}}
                orders=[dict(id=k,kind="image",refs=[],params={"/size":"1280x720"},prompt=k) for k in ("first","second")]
                with patch.object(project.time,"sleep"),patch.object(project,"launch",build),patch.object(project,"exchange",exchange),patch.object(project,"cli",status),\
                        patch.object(project,"progress"),patch.object(project,"rpc",return_value=dict(status="failed",id="b",resultJson='{"fundsState":"released"}')):
                    result=project.run("batch",orders,{"image":{}})
                    self.assertEqual(result["first"]["resourceId"],"first")
                    self.assertEqual(result["second"]["resourceId"],"second-2")
                    self.assertEqual(project.run("batch",orders,{"image":{}}),result)
                    self.assertEqual(attempts,["first","second","second-2"])
                    self.assertEqual(polls.count("first"),2)
            finally:
                os.chdir(before)
