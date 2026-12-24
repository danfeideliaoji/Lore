// Local, synthetic browser acceptance server. Never loads user cards or model keys.
import http from 'node:http';
import { spawn } from 'node:child_process';
import { mkdir, writeFile } from 'node:fs/promises';
import path from 'node:path';
import readline from 'node:readline';

const root = path.resolve((process.env.LORE_BROWSER_ROOT ?? process.env.STORY_STUDIO_BROWSER_ROOT) || '.tmp-studio-browser'); await mkdir(root, { recursive: true });
const fixture = { data: { name: '柳寒衣 · 网页验收', description: '本地模拟故事，仅用于验证页面与存档。', first_mes: '后山月色正浓。你与柳寒衣约好三日后归还玉佩。', character_book: { name: '后山札记', entries: [{ keys: ['钥匙'], content: '铜钥匙可以打开后山旧屋。', enabled: true, comment: '旧屋钥匙' }, { keys: ['玉佩', '后山'], content: '三日之约尚未兑现。', enabled: true, comment: '三日之约' }] } } };
await writeFile(path.join(root, 'card.json'), JSON.stringify(fixture));
let calls = 0, summaryCalls = 0, loseNext = false, child, appPort, editedLoreObserved=false;
let selectedSkillObserved = false, disabledSkillObserved = false;
const listen = server => new Promise(resolve => server.listen(0, '127.0.0.1', () => resolve(server.address().port)));
const read = async req => { let body = ''; for await (const chunk of req) body += chunk; return body; };
const mock = http.createServer(async (req, res) => {
  if (req.url !== '/chat/completions') { res.writeHead(404).end(); return; }
  const input = JSON.parse(await read(req)); const messages = input.messages;
  editedLoreObserved ||= messages[0].content.includes('浏览器编辑验收：铜钥匙由柳寒衣保管');
  selectedSkillObserved = messages[0].content.includes('HTTP-SKILL-END');
  disabledSkillObserved ||= messages[0].content.includes('HTTP-SKILL-DISABLED');
  const summarizing = messages[0].content.includes('剧情摘要任务'); let content;
  if (input.tools?.some(tool=>tool.function?.name==='submit_interactive_turn')) {
    calls++;
    const action=messages.findLast(message=>message.role==='user')?.content||'';
    const stateText=messages[0].content.split('【当前状态】\n')[1]?.split('\n【剧情摘要】')[0];
    const state=stateText?JSON.parse(stateText):{};
    const transfer=action.includes('钥匙')&&!state.inventory?.['钥匙'];
    const narrative=transfer?'柳寒衣接过铜钥匙，将它收进衣袖。两人来到后山旧屋门前。“三日后归还玉佩，这个约定仍算数。”她望向旧屋，等你决定下一步。':'柳寒衣停在旧屋门前，指尖轻触衣袖里的铜钥匙，等你的回应。';
    const submission={state_changes:transfer?[{kind:'inventory',key:'钥匙',value:'柳寒衣'},{kind:'location',value:'后山旧屋门前'},{kind:'goal',key:'三日之约',value:'三日后归还玉佩'}]:[]};
    if(!messages[0].content.includes('committed_future_plan')&&!messages[0].content.includes('disabled. Do not submit plan_update'))submission.plan_update={mode:'replace_document',markdown:'## 近期安排\n调查后山旧屋，回应玩家选择。\n\n## 未解决线索\n玉佩约定仍待履行。'};
    res.setHeader('Content-Type','application/json');res.end(JSON.stringify({choices:[{message:{role:'assistant',content:narrative,...(calls===1?{reasoning_content:'【模拟接口公开文本】根据本轮钥匙与旧屋设定生成回应。'}:{}),tool_calls:[{id:`submit-${calls}`,type:'function',function:{name:'submit_interactive_turn',arguments:JSON.stringify(submission)}}]},finish_reason:'tool_calls'}]}));return;
  } else if (summarizing) { summaryCalls++; content = '主角已将钥匙交给柳寒衣，承诺三日后归还玉佩。旧屋的线索仍待查明。'; }
  else { res.writeHead(400).end('Native turn submission tools required'); return; }
  res.setHeader('Content-Type', 'application/json'); res.end(JSON.stringify({ choices: [{ message: { role: 'assistant', content }, finish_reason: 'stop' }] }));
});
const mockPort = await listen(mock);
const reservation = http.createServer(); appPort = await listen(reservation); await new Promise(resolve => reservation.close(resolve));
async function start() {
  child = spawn(path.resolve((process.env.LORE_BROWSER_BINARY ?? process.env.STORY_STUDIO_BROWSER_BINARY)||'bin/Lore.exe'), [], { cwd: process.cwd(), windowsHide: true, stdio: ['ignore', 'pipe', 'pipe'], env: { ...process.env, LORE_OPEN_BROWSER: 'false', PORT: String(appPort), LORE_PROJECT_ROOT:path.join(root,'projects'), LORE_STORY_ROOT: path.join(root, 'stories'), LORE_WORLD_BOOK_ROOT: path.join(root,'worldbooks'), LORE_CARD_PATH: '', LORE_WORLD_BOOK_ID: '', LLM_API_BASE: `http://127.0.0.1:${mockPort}`, LLM_MODEL: 'browser-mock', LLM_API_KEY: 'synthetic-browser-key', LORE_MAX_TURN_CALLS:'5', LORE_PLANNING_ENABLED:'true', LLM_THINKING_MODE:'' } });
  child.stdout.on('data', () => {}); child.stderr.on('data', data => process.stderr.write(data));
  for (let i=0;i<60;i++) { try { const r=await fetch(`http://127.0.0.1:${appPort}/api/session`); if(r.ok)return; } catch {} await new Promise(resolve=>setTimeout(resolve,200)); }
  throw Error('Lore did not start');
}
async function stop() { if(child && child.exitCode===null) { const done = new Promise(resolve=>child.once('exit',resolve)); child.kill(); await done; } }
await start();
const proxy = http.createServer(async (req,res) => {
  if(req.url==='/test/status') {res.setHeader('Content-Type','application/json');res.end(JSON.stringify({calls,summaryCalls,editedLoreObserved,selectedSkillObserved,disabledSkillObserved,appPort,mockPort,fixture:path.join(root,'card.json')}));return;}
  if(req.url==='/test/lose-response' && req.method==='POST') {loseNext=true;res.end('armed');return;}
  if(req.url==='/test/restart' && req.method==='POST') {await stop();await start();res.end('restarted');return;}
  if(req.url==='/test/stop' && req.method==='POST') {res.end('stopped');void shutdown();return;}
  try {
    const chunks=[]; for await(const chunk of req)chunks.push(chunk);
    const headers={...req.headers};delete headers.host; delete headers.connection; delete headers['content-length'];
    const response=await fetch(`http://127.0.0.1:${appPort}${req.url}`,{method:req.method,headers,body:chunks.length?Buffer.concat(chunks):undefined});
    const body=Buffer.from(await response.arrayBuffer());
    if(req.url==='/api/action' && loseNext){loseNext=false;res.destroy();return;}
    res.statusCode=response.status;for(const[k,v]of response.headers){if(!['transfer-encoding','content-encoding','content-length','connection'].includes(k))res.setHeader(k,v);}res.end(body);
  } catch {res.writeHead(503,{'Content-Type':'application/json'}).end(JSON.stringify({error:'验收服务正在重启'}));}
});
const proxyPort = await listen(proxy);
const metadata={url:`http://127.0.0.1:${proxyPort}`,mockURL:`http://127.0.0.1:${mockPort}`,fixture:path.join(root,'card.json')};
await writeFile(path.join(root,'server.json'),JSON.stringify(metadata));console.log(JSON.stringify(metadata));
let closing=false;
async function shutdown(){if(closing)return;closing=true;await stop();proxy.close();mock.close();process.exit(0);}
readline.createInterface({input:process.stdin}).on('line',line=>{if(line==='stop')void shutdown();});
process.once('SIGINT',()=>{void shutdown();});process.once('SIGTERM',()=>{void shutdown();});
