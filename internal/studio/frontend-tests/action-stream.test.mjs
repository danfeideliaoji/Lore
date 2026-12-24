import test from 'node:test';
import assert from 'node:assert/strict';
import { readActionStream, newLiveAction, accumulateAction } from '../assets/action-stream.mjs';
import { StoryClient } from '../assets/story-client.mjs';
import { canEditStory } from '../assets/editor-state.mjs';
import { attachLiveTurn } from '../assets/live-turn.mjs';

const identity = { story_id:'s', request_id:'r' };
const event = (type,seq,data={},more={}) => ({type,seq,...identity,execution_id:'exec',model_call:1,data,...more});
const encode = e => `event: ${e.type}\r\ndata: ${JSON.stringify(e)}\r\n\r\n`;
const wireResponse = text => new Response(new ReadableStream({start(c){for(const b of new TextEncoder().encode(text))c.enqueue(Uint8Array.of(b));c.close();}}),{headers:{'Content-Type':'text/event-stream'}});
test('multiple prose responses use the same paragraph boundary as canonical narrative',()=>{
 const live=newLiveAction();accumulateAction(live,event('text_delta',1,{delta:' 第一段。 '}));accumulateAction(live,event('text_delta',2,{delta:'第二段。'},{model_call:2}));assert.equal(live.text,'第一段。\n\n第二段。');
});

test('worldbook observation is request-bound, visible during generation and cannot inject unbounded names',async()=>{
 const live=newLiveAction();
 const context={entries_scanned:356,matched:7,used:5,omitted:2,names:['旧屋']};
 await readActionStream(wireResponse(encode(event('accepted',1))+encode(event('context_ready',2,context))+encode(event('committed',3))),identity,e=>accumulateAction(live,e));
 assert.deepEqual(live.context,context);
 assert.throws(()=>accumulateAction(newLiveAction(),event('context_ready',1,{...context,names:['x'.repeat(121)]})),/世界书/);
});
test('commit_unknown survives a transport error after the failed terminal',async()=>{
 const store=new Map(),storage={getItem:k=>store.get(k),setItem:(k,v)=>store.set(k,v),removeItem:k=>store.delete(k)};
 const current={has_card:true,is_configured:true,history:[],memory:{story_id:'s',turn_id:0,state:{}}};
 let controller;
 const client=new StoryClient({storage,uuid:()=> 'r',fetch:async path=>path==='/api/session'?new Response(JSON.stringify(current)):new Response(new ReadableStream({start(c){controller=c}}),{headers:{'Content-Type':'text/event-stream'}})});
 await client.refresh();const running=client.send('行动');
 controller.enqueue(new TextEncoder().encode(encode(event('accepted',1))+encode(event('failed',2,{error:'unknown',status:503,commit_unknown:true,recovery_required:true}))));
 await new Promise(r=>setImmediate(r));controller.error(Error('transport cut after terminal'));await running;
 assert.equal(client.value.recoveryRequired,true);assert.equal(client.value.pending.recovery_required,true);client.dispose();
});
test('SSE accepts byte-split Chinese, CRLF, multiline JSON and comments', async()=>{
  const events=[];
  const wire=':comment\r\n\r\n'+encode(event('accepted',1))+encode(event('text_delta',2,{delta:'柳寒衣'})).replace(',"seq"',',\r\ndata: "seq"')+encode(event('committed',3));
  await readActionStream(wireResponse(wire),identity,e=>events.push(e)); assert.equal(events[1].data.delta,'柳寒衣');
});
test('SSE rejects missing terminal, old execution, duplicate seq, malformed and oversized frames',async()=>{
  const start=encode(event('accepted',1));
  for(const wire of [start,start+encode(event('text_delta',1)),start+encode(event('text_delta',2,{}, {execution_id:'old'})),start+'data: bad\n\n',start+encode(event('text_delta',2,{delta:'x'.repeat(65536)})),start+encode(event('committed',2))+encode(event('failed',3))]) await assert.rejects(readActionStream(wireResponse(wire),identity,()=>{}));
});
test('live view coalesces frames, separates calls, preserves disclosure and old reading position',()=>{
 class El {constructor(tag){this.tag=tag;this.children=[];this.dataset={};this.open=false;}append(...x){this.children.push(...x)}replaceChildren(...x){this.children=x}setAttribute(){}}
 const container=new El('section'),scroller={scrollTop:25,scrollHeight:2000,clientHeight:500};let frames=[];
 const render=attachLiveTurn(container,scroller,{document:{createElement:tag=>new El(tag)},frame:f=>frames.push(f)});
 const live=newLiveAction();accumulateAction(live,event('accepted',1));accumulateAction(live,event('text_delta',2,{delta:'<script>安全文本</script>'}));accumulateAction(live,event('thinking_delta',3,{delta:'公开思考'}));
 render(live);render(live);assert.equal(frames.length,1);frames.shift()();
 assert.equal(container.children.find(child=>child.className==='prose-section live-prose').textContent,'<script>安全文本</script>');assert.equal(scroller.scrollTop,25);
 const detail=container.children.find(child=>child.className==='live-thinking').children[0];detail.open=true;
 accumulateAction(live,event('thinking_delta',4,{delta:'续接'}));render(live);frames.shift()();assert.equal(detail.open,true);assert.equal(detail.children[1].textContent,'公开思考续接');
 accumulateAction(live,event('failed',5,{error:'截断'}));render(live);frames.shift()();assert.match(container.children[0].textContent,/未保存/);
 render(null);frames.shift()();assert.equal(container.hidden,true);assert.equal(container.children.length,0);
});
test('lore tool status is a read result and does not claim a committed or rejected turn',()=>{
 class El {constructor(tag){this.tag=tag;this.children=[];this.dataset={};}append(...x){this.children.push(...x)}replaceChildren(...x){this.children=x}setAttribute(){}}
 const container=new El('section'),scroller={scrollTop:0,scrollHeight:100,clientHeight:100};
 const render=attachLiveTurn(container,scroller,{document:{createElement:tag=>new El(tag)},frame:f=>f()});
 const live=newLiveAction();
 accumulateAction(live,event('tool_call',1,{call_id:'read',tool_index:0,name:'read_lore_items'}));
 accumulateAction(live,event('tool_result',2,{call_id:'read',tool_index:0,kind:'lore',ok:true,names:['雾港'],count:1}));
 render(live);
 const status=container.children.find(child=>child.className==='live-tools').children[0].children[1].textContent;
 assert.match(status,/查阅完成/);assert.match(status,/雾港/);assert.doesNotMatch(status,/需要补交|等待保存|undefined/);
 assert.equal(live.text,'');
});
test('real ReadableStream preview arrives before completion, stays outside session/storage and is replaced after readback',async()=>{
 let c,current={has_card:true,is_configured:true,history:[],memory:{story_id:'s',turn_id:0,state:{}}};const store=new Map();
 const storage={getItem:k=>store.get(k),setItem:(k,v)=>store.set(k,v),removeItem:k=>store.delete(k)};
 const fetch=async(path)=>path==='/api/session'?new Response(JSON.stringify(current)):new Response(new ReadableStream({start(v){c=v}}),{headers:{'Content-Type':'text/event-stream'}});
 const client=new StoryClient({fetch,storage,uuid:()=> 'r'});await client.refresh();const running=client.send('行动');
 const send=e=>c.enqueue(new TextEncoder().encode(encode(e)));
 send(event('accepted',1));send(event('thinking_delta',2,{delta:'公开思考'}));send(event('text_delta',3,{delta:'正文预览'}));
 await new Promise(r=>setImmediate(r));assert.equal(client.value.live.text,'正文预览');assert.equal(client.value.session.history.length,0);assert.ok(![...store.values()].join('').includes('公开思考'));
 current={...current,history:[{id:1,request_id:'r',player_input:'行动',model_output:'正文预览'}],memory:{...current.memory,turn_id:1}};
 send(event('committed',4));c.close();await running;assert.equal(client.value.live,null);assert.equal(client.value.pending,null);assert.equal(client.value.session.history.length,1);client.dispose();
});

test('confirmed generation failure keeps an editable draft and allows a changed action', async () => {
 const requests = [];
 let current = {has_card:true,is_configured:true,history:[],memory:{story_id:'s',turn_id:0,state:{}}};
 const store = new Map();
 const client = new StoryClient({
  uuid: () => requests.length === 0 ? 'r' : 'revised',
  storage: {getItem:k=>store.get(k),setItem:(k,v)=>store.set(k,v),removeItem:k=>store.delete(k)},
  fetch: async (path, options) => {
   if (path === '/api/session') return new Response(JSON.stringify(current));
   const request = JSON.parse(options.body);
   requests.push(request);
   if (requests.length === 1) return wireResponse(encode(event('accepted',1)) +
     encode(event('text_delta',2,{delta:'失败预览'})) +
     encode(event('failed',3,{error:'模型截断',status:500,commit_unknown:false,recovery_required:false})));
   current = {...current, history:[{id:1,request_id:request.request_id,player_input:request.action,model_output:'正式正文'}],
     memory:{...current.memory,turn_id:1}};
   const ids = {request_id:request.request_id};
   // Losing the terminal of the revised action still reconciles from history.
   return wireResponse(encode(event('accepted',1,{},ids)) + encode(event('text_delta',2,{delta:'正式正文'},ids)));
  },
 });
 await client.refresh();
 assert.equal(await client.send('原行动'), false);
 assert.equal(client.value.pending, null);
 assert.equal(client.value.draft, '原行动');
 assert.equal(canEditStory(client.snapshot()), true);
 assert.equal(client.value.live.terminal, 'failed');
 assert.equal(client.value.session.history.length, 0);
 assert.equal(store.size, 0);
 assert.equal(await client.send('改过的行动'), true);
 assert.deepEqual(requests.map(req=>[req.request_id,req.action]), [['r','原行动'],['revised','改过的行动']]);
 assert.equal(client.value.pending, null);
 assert.equal(client.value.live, null);
 client.dispose();
});

test('a busy rejection keeps the original action pending for reconciliation', async () => {
 const current = {has_card:true,is_configured:true,history:[],memory:{story_id:'s',turn_id:0,state:{},busy:true}};
 const store = new Map();
 const client = new StoryClient({
  uuid: () => 'r',
  storage: {getItem:k=>store.get(k),setItem:(k,v)=>store.set(k,v),removeItem:k=>store.delete(k)},
  fetch: async path => path === '/api/session' ? new Response(JSON.stringify(current)) :
   new Response(JSON.stringify({error:'正在生成',commit_unknown:false,recovery_required:false}),{status:409}),
 });
 await client.refresh();
 assert.equal(await client.send('原行动'),false);
 assert.equal(client.value.pending.request_id,'r');
 assert.equal(store.size,1);
 client.dispose();
});
