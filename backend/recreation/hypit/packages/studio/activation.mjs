// The local endpoint submits only accepted Pi directions through the Studio worker.
import {createRuntimeEndpointAdapterFacet} from '@hypit/runtime-local/extension';
import {defineEndpoint,wakeAfter} from '@hypit/hypit/endpoint';
import {canonicalize} from '@hypit/hypit/protocol';
import {generationTypes,sealGeneratedImageSet,sealGeneratedVideoSet} from '@hypit/generation';
import {readFile,writeFile,rename} from 'node:fs/promises';
import {createHash} from 'node:crypto';
import {fileURLToPath} from 'node:url';
import {join} from 'node:path';
import assert from 'node:assert/strict';
const root=fileURLToPath(new URL('../../',import.meta.url));
const path=(key,suffix)=>join(root,'exchange',key+'.'+suffix);
const hash=b=>createHash('sha256').update(b).digest('hex');
const json=async p=>JSON.parse(await readFile(p,'utf8'));
const kinds=[['image','@oceanway/image26','gpt-image-2.6-flare'],['video','@hypit/seedance','seedance-2'],['video','@hypit/seedance','seedance-2-mini']];
async function request(c,kind,model){
  const ports=c.need.constraints.ports;
  const config=await json(join(root,'approved.json'));
  const prompt=ports.prompt[0]; const refs=[];
  for(const values of Object.values(ports))for(const v of values)if(v?.artifact){
    const bytes=await c.resources.get(v.artifact.resource);assert.equal(bytes.byteLength,v.artifact.size);
    refs.push({sha256:hash(bytes),role:v.role,personReference:v.fields?.personReference});
  }
  const entries=config.filter(x=>x.kind===kind&&x.prompt===prompt&&x.refs.length===refs.length&&refs.every((r,i)=>r.sha256===x.refs[i].sha256&&r.role===x.refs[i].role));
  assert.equal(entries.length,1,'No unique direction for this exact prompt and ordered media');const entry=entries[0];
  if(kind==='image')assert.equal(ports.size[0],entry.params['/size']);
  else {
    assert.equal(model,entry.model.channelModelKey.startsWith('seedance-2.0-mini')?'seedance-2-mini':'seedance-2','Seedance model changed');
    assert.deepEqual(refs.map(r=>r.personReference),entry.refs.map(r=>r.personReference),'Person reference metadata changed');
    assert.equal(ports.duration[0],entry.params['/duration']);assert.equal(ports.resolution[0],entry.params['/resolution']);
    assert.equal(ports.aspectRatio[0],entry.params['/ratio']);assert.equal(ports.generateAudio[0],true);
  }
  const command='hypit_'+hash(JSON.stringify(entry));const doc={...entry,commandId:command};
  const tmp=path(command,'tmp');await writeFile(tmp,JSON.stringify(doc,null,2));await rename(tmp,path(command,'request.json'));
  return {command,kind};
}
async function receipt(h){
  const r=await json(path(h.command,'receipt.json')).catch(e=>{if(e.code!=='ENOENT')throw e});
  if(r){assert.equal(r.commandId,h.command);assert.equal(r.kind,h.kind);assert.ok(r.taskId)}return r;
}
function driver(kind,model){return {
  async start(c){const h=await request(c,kind,model);return wakeAfter(h,2000,Date.now(),{phase:'Studio request'});},
  async poll(c){const h=c.handle;const r=await receipt(h);const receiptId=r?{receipt:{id:r.taskId}}:{};
    if(r&&['failed','cancelled'].includes(r.status))return {status:'failed',failure:{code:'STUDIO_TASK_STOPPED',message:r.status},...receiptId};
    if(r?.status==='succeeded')return {status:'ready',handle:h,...receiptId};
    return {...wakeAfter(h,5000,Date.now(),{phase:r?.status??'Awaiting Studio Task'}),...receiptId};},
  async collect(c){const h=c.handle;const r=await receipt(h);assert.equal(r.status,'succeeded');assert.ok(r.resourceId);
    const bytes=await readFile(path(h.command,'result'));assert.equal(hash(bytes),r.sha256);assert.ok(r.mime.startsWith(kind+'/'));
    const blob=await c.resources.put(bytes,r.mime);const value=kind==='image'?sealGeneratedImageSet({images:[blob]}):sealGeneratedVideoSet({videos:[blob]});
    return {status:'completed',result:{value:{kind:'inline',value:canonicalize(value)}},receipt:{id:r.taskId}};}
}}
const studio=createRuntimeEndpointAdapterFacet({use:'@oceanway/studio',activate:({instance,pool})=>({endpoint:defineEndpoint({instance,pool,defaultConcurrency:8,
  capabilities:kinds.map(([kind,name,model])=>({capability:{module:{name,version:'1'},name:model},returns:kind==='image'?generationTypes.imageSet:generationTypes.videoSet,lifecycle:'asynchronous',endpoint:driver(kind,model),capacity:model,supports:()=>({status:'supported'})}))
})})});
export const hypitPackage={format:'hypit.package@1',facets:[studio]};export default hypitPackage;
