import test from 'node:test';
import assert from 'node:assert/strict';
import * as storyTransport from '../assets/story-client.mjs';
const { StoryClient } = storyTransport;

const session = (history = [], story = 'story-1') => ({ has_card: true, card: { name: '柳寒衣', first_message: '明日去后山。' }, history, is_configured: true, llm: { model: 'mock' }, memory: { persistent: true, story_id: story, turn_id: history.length, busy: false, state: {}, summary: {} } });
const response = (data, status = 200) => ({ ok: status < 400, status, json: async () => data });

test('target length defaults to 2000 and retry preserves the requested length', async () => {
  const store = storage(), requests = []; let current = session(), succeed = false;
  const fetch = async (url, options) => {
    if (url === '/api/session') return response(current);
    const body = JSON.parse(options.body); requests.push(body);
    if (!succeed) throw new TypeError('offline');
    current = session([{id: 1, request_id: body.request_id, player_input: body.action, target_chars: body.target_chars, model_output: '正文'}]);
    return response({});
  };
  let client = make(fetch, store); await client.refresh(); await client.send('行动', 3200);
  assert.equal(requests[0].target_chars, 3200); client.dispose();
  client = make(fetch, store); await client.refresh(); succeed = true; await client.retry();
  assert.equal(requests[1].target_chars, 3200); assert.equal(client.snapshot().pending, null);
  await client.send('继续', 2000); assert.equal(requests[2].target_chars, 2000); client.dispose();
});
function storage() { const entries = new Map(); return { getItem: key => entries.get(key) ?? null, setItem: (key, value) => entries.set(key, value), removeItem: key => entries.delete(key) }; }
function make(fetch, store = storage()) { return new StoryClient({ fetch, storage: store, uuid: () => 'request-fixed', timeout: 1000 }); }

test('opening selection restarts with project and story identity then reads saved choice', async () => {
 let current={...session(),project:{id:'project-1'}},submitted;
 const client=make(async(url,options)=>{
  if(url==='/api/session')return response(current);
  submitted=JSON.parse(options.body);
  current={...current,card:{...current.card,opening_id:'alt-3'},memory:{...current.memory,story_id:'new-story'}};
  return response({success:true});
 });
 await client.refresh();
 assert.ok(await client.restart('alt-3'));
 assert.deepEqual(submitted,{project_id:'project-1',story_id:'story-1',opening_id:'alt-3'});
 assert.equal(client.snapshot().session.card.opening_id,'alt-3');
 client.dispose();
});

test('turn controls are submitted without changing saved request tracking', async()=>{
 let body;
 const client=make(async(url,options)=>{
  if(url==='/api/session')return response(session());
  body=JSON.parse(options.body);return response({success:true});
 });
 await client.refresh();
 assert.ok(await client.configure({api_base:'http://model',model:'m',planning_enabled:false,max_turn_calls:2}));
 assert.ok(!('turn_mode' in body));assert.equal(body.planning_enabled,false);assert.equal(body.max_turn_calls,2);
 assert.equal(client.snapshot().pending,null);client.dispose();
});

test('lost successful response is reconciled from journal without resending', async () => {
  let current = session(), posts = 0;
  const client = make(async (url, options) => {
    if (url === '/api/session') return response(current);
    posts++; const req = JSON.parse(options.body);
    current = session([{ id: 1, request_id: req.request_id, player_input: req.action, model_output: '收下钥匙' }]);
    throw new TypeError('response lost');
  });
  await client.refresh(); await client.send('交钥匙');
  assert.equal(posts, 1); assert.equal(client.snapshot().session.history.length, 1);
  assert.equal(client.snapshot().pending, null); client.dispose();
});

test('failure and page reload reuse original action ID and action text', async () => {
  const store = storage(); const requests = []; let succeed = false; let current = session();
  const fetch = async (url, options) => {
    if (url === '/api/session') return response(current);
    const req = JSON.parse(options.body); requests.push(req);
    if (!succeed) throw new TypeError('offline');
    current = session([{ id: 1, request_id: req.request_id, player_input: req.action, model_output: '已回复' }]);
    return response({ turn: current.history[0], story_id: 'story-1' });
  };
  let client = make(fetch, store); await client.refresh(); await client.send('交钥匙');
  assert.equal(client.snapshot().pending.request_id, 'request-fixed'); client.dispose();
  client = make(fetch, store); await client.refresh(); succeed = true;
  await client.retry(); assert.deepEqual(requests[0], requests[1]);
  assert.equal(client.snapshot().pending, null); client.dispose();
});

test('double send has one in-flight request and blocks mutations', async () => {
  let release; let posts = 0;
  const client = make(async (url) => {
    if (url === '/api/session') return response(session());
    posts++; await new Promise(resolve => { release = resolve; }); return response({ error: '模型失败' }, 500);
  });
  await client.refresh(); const active = client.send('行动');
  await client.send('重复'); await client.restart();
  assert.equal(posts, 1); release(); await active;
  assert.ok(client.snapshot().pending); client.dispose();
});

test('perspective changes during generation only apply to new actions', async () => {
  const store = storage();
  const requests = [];
  let current = session(), release;
  const fetch = async (url, options) => {
    if (url === '/api/session') return response(current);
    const body = JSON.parse(options.body);
    requests.push(body);
    if (requests.length === 1) {
      await new Promise(resolve => { release = resolve; });
      throw new TypeError('response lost');
    }
    if (requests.length === 2) current = session([{ id: 1, request_id: body.request_id, player_input: body.action, roleplay_as: '沈砚' }]);
    return response({});
  };
  let client = make(fetch, store);
  await client.refresh();
  client.setPlayMode('roleplay', '沈砚');
  const active = client.send('你看见什么了？');
  client.setPlayMode('world');
  client.setPlayMode('roleplay', '关叔');
  release();
  await active;
  client.dispose();

  client = make(fetch, store);
  await client.refresh();
  assert.deepEqual(client.snapshot().playMode, { mode: 'roleplay', character: '关叔' });
  await client.retry();
  assert.deepEqual(requests[0], requests[1]);
  assert.equal(requests[1].roleplay_as, '沈砚');
  await client.send('再问一个问题');
  assert.equal(requests[2].roleplay_as, '关叔');
  current = session([], 'story-2');
  await client.refresh();
  assert.equal(client.snapshot().playMode.mode, 'world');
  client.dispose();
});

test('changed story or advanced version clears stale retry and preserves draft', async () => {
  for (const next of [session([], 'new-story'), session([{ id: 1, request_id: 'other', model_output: '其他行动' }])]) {
    let current = session(); let posts = 0;
    const client = make(async (url) => { if (url === '/api/session') return response(current); posts++; throw new TypeError('offline'); });
    await client.refresh(); await client.send('旧行动'); current = next; await client.refresh();
    assert.equal(client.snapshot().pending, null); assert.equal(client.snapshot().draft, '旧行动');
    await client.retry(); assert.equal(posts, 1); client.dispose();
  }
});

test('unknown commit remains pending through refresh and exposes recovery direction', async () => {
  const client = make(async url => url === '/api/session' ? response(session()) : response({ error: '请重启后检查', commit_unknown: true }, 503));
  await client.refresh(); await client.send('行动'); await client.refresh();
  assert.ok(client.snapshot().pending); assert.ok(client.snapshot().recoveryRequired);
  client.dispose();
});

test('local storage failure prevents issuing an untracked action', async () => {
  let posts = 0;
  const client = make(async url => { if (url === '/api/session') return response(session()); posts++; return response({}); }, { getItem: () => null, setItem: () => { throw Error('disabled'); }, removeItem() {} });
  await client.refresh(); await client.send('行动'); assert.equal(posts, 0);
  assert.match(client.snapshot().error, /存储/); client.dispose();
});

test('model key never enters browser storage and empty key preserves server config', async () => {
  const store = storage(); const bodies = [];
  const client = make(async (url, options) => { if (url === '/api/session') return response(session()); bodies.push(JSON.parse(options.body)); return response({ success: true }); }, store);
  await client.refresh(); await client.configure({ api_base: 'http://model', model: 'm', api_key: 'secret' });
  await client.configure({ api_base: 'http://model', model: 'm', api_key: '' });
  assert.equal(bodies[0].api_key, 'secret'); assert.equal(bodies[1].api_key, undefined);
  assert.equal(store.getItem('lore.pending.v1'), null); client.dispose();
});

test('unhealthy journal blocks new actions after unknown card or restart outcome', async () => {
  let posts=0;const current=session();current.memory.recovery_required=true;
  const client=make(async url=>{if(url==='/api/session')return response(current);posts++;return response({});});
  await client.refresh();await client.send('新的行动');await client.restart();
  assert.equal(posts,0);assert.ok(client.snapshot().recoveryRequired);client.dispose();
});

test('failed initial or subsequent observation blocks card replacement and restart', async () => {
  let posts=0, fail=false;
  const client=make(async url=>{if(url==='/api/session'){if(fail)throw TypeError('offline');return response(session());}posts++;return response({});});
  fail=true;await client.refresh();await client.upload(new File(['{}'],'card.json'));await client.restart();assert.equal(posts,0);
  fail=false;await client.refresh();fail=true;await client.refresh();await client.upload(new File(['{}'],'card.json'));await client.restart();assert.equal(posts,0);
  client.dispose();
});

test('back-forward cache restore reads current story and remains interactive', async () => {
  let current=session(),sent=null;
  const client=make(async(url,options)=>{if(url==='/api/session')return response(current);sent=JSON.parse(options.body);current=session([{id:1,request_id:sent.request_id,player_input:sent.action,model_output:'返回后回复'}],'story-2');return response({});});
  const page=new EventTarget();storyTransport.bindPageLifecycle(client,page);
  await client.refresh();const hide=new Event('pagehide');Object.defineProperty(hide,'persisted',{value:true});page.dispatchEvent(hide);
  current=session([],'story-2');const show=new Event('pageshow');Object.defineProperty(show,'persisted',{value:true});page.dispatchEvent(show);
  await new Promise(resolve=>setImmediate(resolve));
  assert.equal(client.snapshot().session.memory.story_id,'story-2');
  await client.send('返回后继续');assert.equal(sent.story_id,'story-2');assert.equal(client.snapshot().pending,null);
  page.dispatchEvent(new Event('pagehide'));assert.equal(await client.refresh(),false);
});

test('turn context budget rejection preserves the action as an editable draft', async () => {
  const store = storage();
  const client = make(async url => url === '/api/session' ? response(session()) :
    response({error:'回合上下文超过容量，本轮未保存'}, 422), store);
  await client.refresh();
  assert.equal(await client.send('继续'), false);
  assert.equal(client.snapshot().pending, null);
  assert.equal(client.snapshot().draft, '继续');
  assert.match(client.snapshot().error, /回合上下文/);
  assert.equal(store.getItem('lore.pending.v1'), null);
  client.dispose();
});

test('branch mutations pin the observed story and journal revision and read back the active line', async () => {
  let current = { ...session(), project: {id:'p'}, branch_revision:'12' };
  const requests = [];
  const client = make(async (url, options) => {
    if (url === '/api/session') return response(current);
    assert.equal(url, '/api/branches');
    requests.push(JSON.parse(options.body));
    current = { ...session([], 'b'), project:{id:'p'}, branch_revision:'13' };
    return response({success:true});
  });
  const fork = {op:'fork', turn:0, name:'大路'};
  assert.equal(await client.branch(fork), false);
  await client.refresh();
  const first = client.branch(fork);
  assert.equal(await client.branch(fork), false);
  assert.equal(await first, true);
  assert.deepEqual(requests, [{...fork,story_id:'story-1',project_id:'p',revision:'12'}]);
  assert.equal(client.snapshot().session.memory.story_id,'b');
  current.memory.busy = true;
  await client.refresh();
  assert.equal(await client.branch({op:'switch',id:'story-1'}), false);
  assert.equal(requests.length,1);
  client.dispose();
});
