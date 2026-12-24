import test from 'node:test';
import assert from 'node:assert/strict';
import { WorldBookClient } from '../assets/worldbook-client.mjs';

const entry=(content='原文',revision='v1',index=0)=>({index,id:'entry-'+index,revision,name:'条目'+index,keys:null,secondary_keys:['第一行\n第二行'],enabled:null,content});
function setup({conflict=false,lost=false,allow=true,confirm=true}={}){
 let current=entry(),gets=0,puts=0;const bodies=[];
 const request=async(path,options={})=>{
  if(path.startsWith('/api/worldbooks'))return {story_id:'s',books:[{book_id:'b',scope:'library',name:'设定',entry_count:2,current:true}]};
  if(path.startsWith('/api/worldbook/entries/')){
   if(options.method==='PUT'){puts++;const payload=JSON.parse(options.body);bodies.push(payload);if(conflict){const error=Error('冲突');error.status=409;throw error;}current={...current,...payload,revision:'v2'};if(lost)throw TypeError('response lost');return current;}
   gets++;return current;
  }
  return {book_id:'b',name:'设定',entry_count:2,total:2,offset:0,limit:30,entries:[{index:0,name:current.name},{index:1,name:'条目1'}]};
 };
 return {model:new WorldBookClient({request,canSave:()=>allow,confirmDiscard:()=>confirm}),bodies,counts:()=>({gets,puts})};
}

test('catalog selection and field edit preserve untouched metadata',async()=>{
 const{model,bodies}=setup();await model.open('s');await model.select(0);model.setField('content','新正文');assert.ok(model.snapshot().dirty);await model.save();
 assert.equal(model.snapshot().entry.revision,'v2');assert.equal(model.snapshot().dirty,false);
 assert.equal(bodies[0].keys,null);assert.deepEqual(bodies[0].secondary_keys,['第一行\n第二行']);assert.equal(bodies[0].enabled,null);
});
test('unsaved form cannot be replaced or closed when confirmation is declined',async()=>{
 const{model,counts}=setup({confirm:false});await model.open('s');await model.select(0);model.setField('content','未保存');
 await model.select(1);assert.equal(model.close(),false);assert.equal(model.snapshot().draft.content,'未保存');assert.equal(counts().gets,1);
});
test('conflict keeps draft and old token for explicit re-read',async()=>{
 const{model,counts}=setup({conflict:true});await model.open('s');await model.select(0);model.setField('content','草稿');assert.equal(await model.save(),false);
 assert.equal(model.snapshot().draft.content,'草稿');assert.equal(model.snapshot().entry.revision,'v1');assert.ok(model.snapshot().conflict);assert.equal(counts().puts,1);
});
test('lost successful save is confirmed by reading exact candidate fields',async()=>{
 const{model,counts}=setup({lost:true});await model.open('s');await model.select(0);model.setField('content','确认正文');assert.equal(await model.save(),true);
 assert.equal(counts().puts,1);assert.equal(model.snapshot().dirty,false);assert.match(model.snapshot().status,/保存/);
});
test('story change or disabled save gate prevents a stale write',async()=>{
 for(const mode of ['story','busy']){const{model,counts}=setup({allow:mode!=='busy'});await model.open('s');await model.select(0);model.setField('content','旧故事草稿');if(mode==='story')model.changeStory('new');await model.save();assert.equal(counts().puts,0);assert.equal(model.snapshot().draft.content,'旧故事草稿');}
});

test('a failed book switch does not show rows from the previous book',async()=>{
 const{model}=setup();await model.open('s');await model.select(0);
 const request=model.request;model.request=async(path,opts)=>{if(path.includes('book_id=other'))throw Error('offline');return request(path,opts);};
 await model.chooseBook({book_id:'other',scope:'library',name:'其他书'});
 assert.equal(model.snapshot().page,null);assert.equal(model.snapshot().entry,null);
});
test('reopening starts at the first unfiltered page',async()=>{
 const{model}=setup();await model.open('s');await model.search('旧过滤',30);assert.ok(model.close());await model.open('s');
 assert.equal(model.snapshot().query,'');assert.equal(model.snapshot().offset,0);
});

test('failed search preserves the query and offset belonging to displayed rows',async()=>{
 const{model}=setup();await model.open('s');const request=model.request;const paths=[];
 model.request=async(path,opts)=>{paths.push(path);if(path.includes('q=failed'))throw Error('search offline');return request(path,opts);};
 await model.search('failed',0);assert.equal(model.snapshot().query,'');assert.equal(model.snapshot().offset,0);
 await model.search(model.snapshot().query,30);assert.ok(paths.at(-1).includes('q=&offset=30'));
});
