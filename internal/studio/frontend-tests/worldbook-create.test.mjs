import test from 'node:test';
import assert from 'node:assert/strict';
import { WorldBookClient } from '../assets/worldbook-client.mjs';

function setup({lost=false,offline=false,storage}={}) {
  const values=new Map(); storage ||= {getItem:key=>values.get(key)||null,setItem:(key,value)=>values.set(key,value),removeItem:key=>values.delete(key)};
  let saved=null,posts=0,lookups=0,unreadable=offline; const bodies=[];
  const request=async(path,options={})=>{
    if(path.startsWith('/api/worldbooks?'))return {story_id:'s',books:[{scope:'current',book_id:'b',name:'世界书',entry_count:saved?3:2,current:true}]};
    if(path.startsWith('/api/worldbook/entry-requests/')){
      lookups++;if(unreadable)throw Error('offline');if(saved)return saved;const error=Error('not found');error.status=404;throw error;
    }
    if(path==='/api/worldbook/entries'&&options.method==='POST'){
      posts++;const body=JSON.parse(options.body);bodies.push(body);
      saved||={...body,index:2,id:'entry-2',revision:'new-revision'};
      if(lost)throw Error('lost response');return saved;
    }
    return {book_id:'b',name:'世界书',entry_count:saved?3:2,total:saved?3:2,offset:0,limit:30,entries:saved?[saved]:[]};
  };
  const make=()=>new WorldBookClient({request,storage,uuid:()=> 'fixed-creation'});
  return {model:make(),make,storage,bodies,counts:()=>({posts,lookups}),online:()=>{unreadable=false}};
}

test('create a lore entry, update catalog count and confirm a lost response without duplicating',async()=>{
  const {model,bodies,counts}=setup({lost:true});await model.open('s');
  assert.ok(model.beginNew());model.setField('name','北门守卫');model.setField('content','守卫知道暗道。');model.setField('keys',['守卫']);
  assert.equal(await model.save(),true);assert.equal(counts().posts,1);assert.equal(counts().lookups,1);
  assert.equal(bodies[0].request_id,'fixed-creation');assert.equal(model.snapshot().entry.index,2);
  assert.equal(model.snapshot().creating,false);assert.equal(model.snapshot().dirty,false);
  assert.equal(model.snapshot().books[0].entry_count,3);
});

test('reload restores the exact unconfirmed creation and resolves it by readback',async()=>{
  const harness=setup({lost:true,offline:true});let model=harness.model;
  await model.open('s');model.beginNew();model.setField('name','线索');model.setField('content','这是一条新线索。');
  assert.equal(await model.save(),false);model.setField('content','不能更改未确认的请求');
  assert.equal(model.snapshot().draft.content,'这是一条新线索。');
  model=harness.make();await model.open('s');assert.equal(model.snapshot().creating,true);
  assert.equal(model.snapshot().draft.content,'这是一条新线索。');harness.online();
  assert.equal(await model.save(),true);assert.equal(harness.counts().posts,1);
});

test('failed browser persistence blocks an untracked creation',async()=>{
  const {model,counts}=setup({storage:{getItem:()=>null,setItem(){throw Error('quota')},removeItem(){}}});
  await model.open('s');model.beginNew();model.setField('name','条目');model.setField('content','正文');
  assert.equal(await model.save(),false);assert.equal(counts().posts,0);
  assert.match(model.snapshot().error,/浏览器|本地存储/);
});
