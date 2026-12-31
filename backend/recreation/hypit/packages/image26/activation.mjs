// Project-local model vocabulary only. No provider, account credentials or execution logic.
import {createAdmissionPackageFacet} from '@hypit/hypit/admission';
import {createProducerPackageFacet} from '@hypit/hypit/producer';
import {createMarkupSurfaceFacet} from '@hypit/hypit/markup';
import {blobTypes} from '@hypit/hypit/blob';
import {textTypes} from '@hypit/hypit/text';
import {generationPort,sealGenerationRequestDraft,sealGenerationMediaBinding,sealGenerationPortTable} from '@hypit/generation';
import {defineExactModelModule,createExactModelPrimaryGenerationFragment,exactModelTextInputName,exactModelMediaInputNames} from '@hypit/generation/model';
const module={name:'@oceanway/image26',version:'1'};
const ports=sealGenerationPortTable({model:'gpt-image-2.6-flare',result:'image',requires:[],ports:[
  {name:'prompt',value:{kind:'text',maxChars:20000},minItems:1,maxItems:1},
  {name:'size',value:{kind:'enum',values:['1280x720','720x1280','1024x1024']},minItems:1,maxItems:1},
  {name:'images',value:{kind:'media',accepts:['image']},minItems:1,maxItems:16}
]});
const def=defineExactModelModule({module,endpoints:[{key:'image',requestTypeName:'Image26Edit',producerName:'request-image26',ports}]});
const ep=def.endpoints.image;
const declaration={name:'edit',tag:'Edit',mode:'structured',outputs:[ep.draftType,ep.mediaBindings.images.type],vocabulary:{
  summary:'Plan an OceanWay image edit with a source view and ordered references.',
  attributes:[{name:'id',kind:'identifier',required:true,summary:'Edit name.'},{name:'size',kind:'string',required:true,summary:'Reference image size.'},{name:'prompt',kind:'reference',required:true,accepts:[textTypes.text],summary:'Visual direction.'}],
  children:[{tag:'Reference',cardinality:'many',summary:'Source or approved identity.',attributes:[{name:'image',kind:'reference',required:true,accepts:[blobTypes.blob],summary:'Image blob.'}]}],
  ports:[{name:'image',type:blobTypes.blob,summary:'Edited image candidate.'}],
  example:'<ow:Edit id="look" size="1280x720" prompt={direction}><ow:Reference image={source}/></ow:Edit>', notes:['Image 2.6 Flare.']
}};
function handler({element,resolveReference}) {
  const {id,prompt}=element.attributes;
  const lookup=(ref,type)=>{
    const x=ref?.kind==='reference' && resolveReference(ref.path);
    if(!x || x.type.name!==type.name || x.type.module.name!==type.module.name || x.type.module.version!==type.module.version) throw Error(`Invalid ${id} reference`);
    return x.ref;
  };
  const records=[], inputs={};
  function bind(name,type,value){
    const key=`${id}.${name}`;
    records.push({id:key,type,value:{kind:'inline',value},range:element.range});
    return {kind:'record',id:key};
  }
  inputs.draft=bind('edit',ep.draftType,sealGenerationRequestDraft(ports,{size:[element.attributes.size]}));
  inputs[exactModelTextInputName('prompt')]=lookup(prompt,textTypes.text);
  const images=element.children.filter(item=>item.kind==='element'||item.value.trim());
  if(!images.length||images.length>16)throw Error('Image 2.6 requires 1–16 image inputs');
  const edges=images.map((item,i)=>{
    if(item.kind!=='element'||item.name.split(':').at(-1)!=='Reference')throw Error('Expected an image reference');
    const name=`ref-${i+1}`, pair=exactModelMediaInputNames(name);
    inputs[pair.binding]=bind(name,ep.mediaBindings.images.type,sealGenerationMediaBinding(generationPort(ports,'images'),{role:'image'}));
    inputs[pair.artifact]=lookup(item.attributes.image,blobTypes.blob);
    return {name,port:'images'};
  });
  const fragment=createExactModelPrimaryGenerationFragment(ep,edges,[{name:'prompt',port:'prompt'}]);
  return {fragments:[fragment],records,components:[{id,inputs,fragment:fragment.id,outputs:{image:`${id}.image`},range:element.range}]};
}
export const hypitPackage={format:'hypit.package@1',modules:[{manifest:def.manifest}],facets:[createProducerPackageFacet(def.component),createAdmissionPackageFacet(def.component),def.facet,createMarkupSurfaceFacet({module,declaration,handler})]};
export default hypitPackage;
