-- Changes to a work and its children are committed with a single dirty key.
-- New snapshots are built off the write path. A tombstone requires an explicit
-- deletion or reassignment, never a missing row in a partial catalog query.
CREATE OR REPLACE FUNCTION ow_dirty_material_project(uid text, app text, pid text, free boolean, gone boolean)
RETURNS void LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
BEGIN
 IF uid IS NULL OR uid='' OR app IS NULL OR app NOT IN ('studio','drama','commerce') OR pid IS NULL OR pid='' THEN RETURN; END IF;
 INSERT INTO studio_material_projects AS m(user_id,product,project_id,standalone,removed,next_at)
 VALUES(uid,app,pid,free,gone,clock_timestamp())
 ON CONFLICT (user_id,product,project_id) DO UPDATE SET
   removed=excluded.removed, wake=m.wake+1, next_at=excluded.next_at,
   state=CASE WHEN m.standalone<>excluded.standalone THEN 'conflict' ELSE 'pending' END
 WHERE m.state<>'conflict';
END $$;

CREATE OR REPLACE FUNCTION ow_dirty_work(pid text)
RETURNS void LANGUAGE sql SET search_path FROM CURRENT AS $$
 SELECT ow_dirty_material_project(user_id,home_site,id,false,false)
 FROM projects WHERE id=pid AND platform_workspace_id='';
$$;

CREATE OR REPLACE FUNCTION ow_material_change() RETURNS trigger
LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
BEGIN
 IF TG_TABLE_NAME='projects' THEN
   IF TG_OP<>'INSERT' AND OLD.platform_workspace_id='' AND
      (TG_OP='DELETE' OR (OLD.user_id,OLD.home_site,OLD.id,OLD.platform_workspace_id)
       IS DISTINCT FROM (NEW.user_id,NEW.home_site,NEW.id,NEW.platform_workspace_id)) THEN
     PERFORM ow_dirty_material_project(OLD.user_id,OLD.home_site,OLD.id,false,true);
   END IF;
   IF TG_OP<>'DELETE' AND NEW.platform_workspace_id='' THEN
     PERFORM ow_dirty_material_project(NEW.user_id,NEW.home_site,NEW.id,false,false);
   END IF;
 ELSIF TG_TABLE_NAME='canvas_projects' THEN
   IF TG_OP<>'INSERT' AND OLD.platform_workspace_id='' AND
      (TG_OP='DELETE' OR (OLD.user_id,OLD.project_id,OLD.id,OLD.platform_workspace_id)
       IS DISTINCT FROM (NEW.user_id,NEW.project_id,NEW.id,NEW.platform_workspace_id)) THEN
     IF OLD.project_id='' THEN PERFORM ow_dirty_material_project(OLD.user_id,'studio',OLD.id,true,true);
     ELSE PERFORM ow_dirty_work(OLD.project_id); END IF;
   END IF;
   IF TG_OP<>'DELETE' AND NEW.platform_workspace_id='' THEN
     IF NEW.project_id='' THEN PERFORM ow_dirty_material_project(NEW.user_id,'studio',NEW.id,true,false);
     ELSE PERFORM ow_dirty_work(NEW.project_id); END IF;
   END IF;
 ELSIF TG_TABLE_NAME='assets' THEN
   PERFORM ow_dirty_work(l.project_id) FROM project_asset_links l WHERE l.asset_id=NEW.id ORDER BY l.project_id;
 ELSIF TG_TABLE_NAME='tasks' THEN
   IF NEW.project_id<>'' AND NEW.platform_workspace_id='' THEN
     PERFORM ow_dirty_work(NEW.project_id);
     PERFORM ow_dirty_material_project(c.user_id,'studio',c.id,true,false) FROM canvas_projects c
       WHERE c.id=NEW.project_id AND c.user_id=NEW.user_id AND c.platform_workspace_id='' AND c.project_id='';
     PERFORM ow_dirty_work(c.project_id) FROM canvas_projects c
       WHERE c.id=NEW.project_id AND c.user_id=NEW.user_id AND c.platform_workspace_id='' AND c.project_id<>'';
   END IF;
 ELSE
   IF TG_OP<>'INSERT' AND (TG_OP='DELETE' OR OLD.project_id IS DISTINCT FROM NEW.project_id) THEN
     PERFORM ow_dirty_work(OLD.project_id);
   END IF;
   IF TG_OP<>'DELETE' THEN PERFORM ow_dirty_work(NEW.project_id); END IF;
 END IF;
 RETURN NULL;
END $$;

CREATE OR REPLACE TRIGGER ow_material_changed AFTER INSERT OR DELETE OR UPDATE OF name,home_site,user_id,platform_workspace_id,cover_resource_id,type
 ON projects FOR EACH ROW EXECUTE FUNCTION ow_material_change();
CREATE OR REPLACE TRIGGER ow_material_changed AFTER INSERT OR DELETE OR UPDATE OF project_id,user_id,platform_workspace_id,title,payload_json
 ON canvas_projects FOR EACH ROW EXECUTE FUNCTION ow_material_change();
CREATE OR REPLACE TRIGGER ow_material_changed AFTER UPDATE OF payload_json,primary_version_id
 ON assets FOR EACH ROW EXECUTE FUNCTION ow_material_change();
CREATE OR REPLACE TRIGGER ow_material_changed AFTER INSERT OR UPDATE OF input_json,result_json
 ON tasks FOR EACH ROW EXECUTE FUNCTION ow_material_change();
DO $$
DECLARE rel text;
BEGIN
 FOREACH rel IN ARRAY ARRAY['project_asset_links','drama_casts','drama_takes','drama_segments','drama_episodes','shot_artifacts'] LOOP
   EXECUTE format('CREATE OR REPLACE TRIGGER ow_material_changed AFTER INSERT OR UPDATE OR DELETE ON %I FOR EACH ROW EXECUTE FUNCTION ow_material_change()',rel);
 END LOOP;
END $$;

-- Seed keys only. The worker requires a fresh, product-specific material grant.
INSERT INTO studio_material_projects (user_id,product,project_id,standalone,next_at)
 SELECT user_id,home_site,id,false,now() FROM projects
 WHERE platform_workspace_id='' AND home_site IN ('studio','drama','commerce') AND user_id<>'' AND id<>''
 ON CONFLICT DO NOTHING;
INSERT INTO studio_material_projects (user_id,product,project_id,standalone,next_at)
 SELECT user_id,'studio',id,true,now() FROM canvas_projects
 WHERE platform_workspace_id='' AND project_id='' AND user_id<>'' AND id<>''
 ON CONFLICT DO NOTHING;
