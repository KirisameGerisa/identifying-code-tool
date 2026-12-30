'use strict';
const $ = id => document.getElementById(id);
const state = {graphs:[], highlights:[], session:localStorage.getItem('graph-agent-session') || '', result:null, selected:null, code:'go_source'};
const esc = value => String(value ?? '').replace(/[&<>"']/g, c => ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
async function api(path, body) {
  const response = await fetch(path, body === undefined ? {} : {method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify(body)});
  let data;
  try {data = await response.json();} catch {throw new Error('服务器未返回有效 JSON');}
  if (!response.ok) throw new Error(data.error || ('HTTP ' + response.status));
  return data;
}
function view(name) {
  document.querySelectorAll('.view').forEach(el => el.hidden = el.id !== 'view-' + name);
  document.querySelectorAll('[data-view]').forEach(el => el.classList.toggle('active', el.dataset.view === name));
  if (name === 'memory') refreshStore();
}
document.querySelectorAll('[data-view]').forEach(button => button.onclick = () => view(button.dataset.view));
function addMessage(text, who='agent') {
  const node = document.createElement('div');node.className = 'message ' + who;
  const label = document.createElement('span');label.className = 'speaker';label.textContent = who === 'user' ? 'YOU' : 'GRAPH AGENT';
  const paragraph = document.createElement('p');paragraph.textContent = text;node.append(label, paragraph);$('messages').append(node);$('messages').scrollTop = $('messages').scrollHeight;
}
function graphSVG(graph) {
  const points = new Map(), chosen = new Set((graph.highlight_vertices || []).map(Number));
  const color = /^#[0-9a-f]{6}$/i.test(graph.highlight_color || '') ? graph.highlight_color : '#e69320';
  const vertices = graph.vertices.map(Number);vertices.forEach((v,i) => {const a=-Math.PI/2+2*Math.PI*i/vertices.length;points.set(v,[150+100*Math.cos(a),128+100*Math.sin(a)]);});
  let out = '<svg viewBox="0 0 300 258" role="img" aria-label="图' + Number(graph.index) + '，' + vertices.length + '个顶点">';
  graph.edges.forEach(edge => {const a=points.get(Number(edge.source)),b=points.get(Number(edge.target));if(a&&b)out += '<line x1="'+a[0]+'" y1="'+a[1]+'" x2="'+b[0]+'" y2="'+b[1]+'" stroke="#b4bfc6" stroke-width="1.8"/>';});
  vertices.forEach(v => {const p=points.get(v),marked=chosen.has(v);if(marked)out += '<circle cx="'+p[0]+'" cy="'+p[1]+'" r="21" fill="none" stroke="'+color+'" stroke-width="2" opacity=".55"/>';
    out += '<g data-vertex="'+v+'" data-highlighted="'+marked+'"><circle cx="'+p[0]+'" cy="'+p[1]+'" r="16" fill="'+(marked?color:'#3658d6')+'"/><text x="'+p[0]+'" y="'+p[1]+'" dy=".35em" text-anchor="middle" fill="white" font-size="12">'+v+'</text></g>';
  });return out+'</svg>';
}
function download(name, content, type='text/plain;charset=utf-8') {
  const url = URL.createObjectURL(new Blob([content],{type})), link=document.createElement('a');
  link.href=url;link.download=name;link.click();setTimeout(()=>URL.revokeObjectURL(url),1000);
}
function showGraphs(graphs) {
  state.graphs=graphs;$('graphs').replaceChildren();$('empty').hidden=graphs.length>0;
  $('resultCount').textContent=graphs.length;$('metricGraphs').textContent=graphs.length || '—';
  $('metricVertices').textContent=graphs.length ? [...new Set(graphs.map(g=>g.vertices.length))].join(' / ') : '—';
  $('metricTriangles').textContent=graphs.reduce((sum,g)=>sum+g.triangle_count,0);
  $('metricValid').textContent=graphs.length?'已验证 ✓':'待执行';$('metricValid').classList.toggle('ok',graphs.length>0);
  $('downloadAll').disabled=!graphs.length;
  graphs.forEach((g,index)=>{
    const card=document.createElement('article');card.className='graph-card';card.dataset.graphIndex=g.index;
    const code=g.identifying_code_valid?JSON.stringify(g.identifying_code):'不存在 / 不可用';
    const method=g.identifying_code_method==='exact-minimum'?'精确最小识别码':g.identifying_code_method==='provided'?'已验证识别码':'贪心识别码';
    const selected=(g.highlight_vertices||[]).length>0;
    card.innerHTML='<h3>图 '+Number(g.index)+(selected?' <span class="highlight-tag">识别码已高亮</span>':'')+'</h3><div class="graph-meta">'+g.vertices.length+' 顶点 · '+g.edges.length+' 条边 · 三角形 '+g.triangle_count+' · '+(g.connected?'连通':'非连通')+'</div>'+graphSVG(g)+'<p class="hint" title="'+esc(g.identifying_code_error||'')+'">'+method+' <b>'+esc(code)+'</b></p><div class="card-actions"><button class="secondary" data-inspect="'+index+'">代码 / DOT ↗</button><button class="secondary" data-svg="'+index+'">SVG ↓</button></div>';
    card.querySelector('[data-inspect]').onclick=()=>inspect(g);
    if(g.code_inspection){const report=document.createElement('details');report.className='code-audit';report.innerHTML='<summary>识别码逐点复核：'+(g.code_inspection.valid?'通过':'不通过')+'</summary><table><thead><tr><th>u</th><th>B(u)（含 u）</th><th>B(u)∩S</th></tr></thead><tbody>'+g.code_inspection.signatures.map(x=>'<tr><td>'+esc(x.vertex)+'</td><td>'+esc(JSON.stringify(x.closed_neighborhood))+'</td><td>'+esc(JSON.stringify(x.intersection))+'</td></tr>').join('')+'</tbody></table><p>'+esc(g.code_inspection.empty_vertices.length?'未支配顶点：'+JSON.stringify(g.code_inspection.empty_vertices):'')+'</p><p>'+esc(g.code_inspection.overlaps.map(x=>'顶点 '+x.u+'、'+x.v+' 的交集重复包含 '+JSON.stringify(x.shared)).join('；')||'无交集冲突')+'</p>';card.append(report);}
    card.querySelector('[data-svg]').onclick=()=>download(g.id+'.svg',g.svg,'image/svg+xml');
    $('graphs').append(card);
  });
}
function applyResult(data) {
  if(data.session_id){state.session=data.session_id;localStorage.setItem('graph-agent-session',state.session);}
  state.result=data;
  if(data.graphs?.length)showGraphs(data.graphs);
  const trace=(data.tools||[]).map(t=>t.name+' ✓').join(' → ');
  if(data.highlights?.length){state.highlights=data.highlights;$('taskStatus').textContent=data.highlights.map(h=>'图'+h.graph_index+'：'+(h.valid?JSON.stringify(h.identifying_code)+' 已高亮':h.error)).join('；')+(trace?' · 实际调用：'+trace:'');}
  else if(data.graphs?.length){$('taskStatus').textContent='已完成 · '+data.graphs.length+' 张图 · 逐图验证 · 两两非同构 · '+data.graphs.filter(g=>g.connected).length+' 张连通'+(trace?' · 实际调用：'+trace:'');}
  if(data.literature?.length)showLiterature(data.literature);
  if(data.knowledge_cards?.length){showKnowledgeCards(data.knowledge_cards);$('taskStatus').textContent='已生成并保存 '+data.knowledge_cards.length+' 张文献知识卡片'+(trace?' · 实际调用：'+trace:'');}
}
async function send(event) {
  event?.preventDefault();if($('send').disabled)return;
  const message=$('prompt').value.trim();if(!message)return;
  const skillFields=cardRequestFields();$('knowledgeSkill').checked=false;
  addMessage(message,'user');$('prompt').value='';$('send').disabled=true;$('send').textContent='执行中…';
  $('taskStatus').textContent='正在理解要求、调用工具和验证结果…';
  try {const result=await api('/api/chat',{message,session_id:state.session,...skillFields});applyResult(result);addMessage(result.reply);if(!result.graphs?.length&&!result.highlights?.length&&!result.knowledge_cards?.length)$('taskStatus').textContent='对话已完成，可继续提问。';}
  catch(error){addMessage('执行失败：'+error.message);$('taskStatus').textContent='执行失败：'+error.message;}
  finally{$('send').disabled=false;$('send').textContent='执行任务 ↑';}
}
$('chatForm').onsubmit=send;
$('prompt').onkeydown=event=>{if(event.key==='Enter'&&(event.ctrlKey||event.metaKey))send(event);};
document.querySelectorAll('[data-example]').forEach(button=>button.onclick=()=>{$('prompt').value=button.dataset.example;$('prompt').focus();});
$('newChat').onclick=()=>{state.session='';localStorage.removeItem('graph-agent-session');$('messages').replaceChildren();addMessage('新对话已开始。上一轮数据仍保存在存储器中。');showGraphs([]);state.result=null;};
$('newChat').addEventListener('click',()=>{$('knowledgeSkill').checked=false;$('knowledgeOutput').hidden=true;});
$('generateForm').onsubmit=async event=>{
  event.preventDefault();const button=event.target.querySelector('button');button.disabled=true;
  try{const data=await api('/api/graphs/generate',{vertices:Number($('vertices').value),count:Number($('graphCount').value),triangle_free:$('triangleFree').checked,connected:$('connected').checked,store:true,session_id:state.session});applyResult(data);addMessage('按明确约束生成并验证了 '+data.graphs.length+' 张图。');}catch(error){addMessage(error.message);}finally{button.disabled=false;}
};
$('downloadAll').onclick=()=>download('graph-task.json',JSON.stringify(state.result||{graphs:state.graphs},null,2),'application/json');
function inspect(graph) {
  state.selected=graph;state.code='go_source';$('inspectTitle').textContent='图 '+graph.index+' · 生成程序与图结构';
  $('inspectGraph').innerHTML=graphSVG(graph);$('inspectStats').textContent=graph.vertices.length+' 顶点 / '+graph.edges.length+' 条边 / '+graph.triangle_count+' 个三角形';
  $('inspectStatus').textContent='';showCode();$('inspector').showModal();
}
function codeText(){return state.code==='edges'?JSON.stringify(state.selected.edges,null,2):state.selected[state.code];}
function showCode(){$('sourceCode').textContent=codeText();document.querySelectorAll('[data-code]').forEach(b=>b.classList.toggle('active',b.dataset.code===state.code));}
document.querySelectorAll('[data-code]').forEach(b=>b.onclick=()=>{state.code=b.dataset.code;showCode();});
$('closeInspector').onclick=()=>$('inspector').close();
$('downloadSVG').onclick=()=>download(state.selected.id+'.svg',state.selected.svg,'image/svg+xml');
$('downloadDOT').onclick=()=>download(state.selected.id+'.dot',state.selected.dot);
$('downloadCode').onclick=()=>download(state.selected.id+({go_source:'.go',dot:'.dot',edges:'.json'}[state.code]),codeText());
$('saveProgram').onclick=async()=>{
  try{const a=await api('/api/store',{kind:'program',name:state.selected.id+'.go',content:state.selected.go_source,metadata:{graph_id:state.selected.id}});$('inspectStatus').textContent='已保存：'+a.id;}catch(e){$('inspectStatus').textContent=e.message;}
};
let artifacts=[];
async function refreshStore(){
  try{artifacts=(await api('/api/store'+($('kindFilter').value?'?kind='+encodeURIComponent($('kindFilter').value):''))).artifacts;renderStore();}
  catch(e){$('store').textContent='读取失败：'+e.message;}
}
function renderStore(){
  const query=$('memorySearch').value.trim().toLowerCase();$('store').replaceChildren();
  artifacts.filter(a=>['graph','program','image','command','note','literature','knowledge_card'].includes(a.kind)&&(!query||[a.id,a.name,a.kind].join(' ').toLowerCase().includes(query))).forEach(a=>{
    const row=document.createElement('div');row.className='store-row';
    row.innerHTML='<div><b>'+esc(a.name||a.id)+'</b><small>'+esc(a.id)+'</small></div><span class="type">'+esc(a.kind)+'</span><button class="secondary">读取</button>';
    row.querySelector('button').onclick=()=>{$('artifactID').value=a.id;$('artifactName').value=a.name;$('artifactKind').value=a.kind;$('artifactContent').value=typeof a.content==='string'?a.content:JSON.stringify(a.content,null,2);$('memoryStatus').textContent='正在编辑 '+a.id;};$('store').append(row);
    if(a.kind==='knowledge_card'){const preview=document.createElement('button');preview.className='secondary';preview.textContent='查看卡片';preview.onclick=()=>{try{showKnowledgeCards([a.content]);view('workspace');}catch{$('memoryStatus').textContent='卡片内容格式已变更，请读取 JSON 检查。';}};row.append(preview);}
  });
  if(!$('store').children.length)$('store').textContent='暂无匹配内容。';
}
$('refresh').onclick=refreshStore;$('kindFilter').onchange=refreshStore;$('memorySearch').oninput=renderStore;
$('clearMemory').onclick=()=>{$('memoryForm').reset();$('artifactID').value='';$('memoryStatus').textContent='';};
$('memoryForm').onsubmit=async event=>{
  event.preventDefault();let content=$('artifactContent').value;try{content=JSON.parse(content);}catch{}
  try{const data=await api('/api/store',{id:$('artifactID').value,kind:$('artifactKind').value,name:$('artifactName').value,content});$('artifactID').value=data.id;$('memoryStatus').textContent='已保存：'+data.id;await refreshStore();}catch(e){$('memoryStatus').textContent=e.message;}
};
$('artifactFile').onchange=event=>{
  const file=event.target.files[0];if(!file)return;
  if(file.size>1000000){$('memoryStatus').textContent='文件请控制在 1 MB 内。';return;}
  const reader=new FileReader();reader.onload=()=>{$('artifactName').value=file.name;$('artifactContent').value=reader.result;if(file.type.startsWith('image/'))$('artifactKind').value='image';};
  if(file.type.startsWith('image/'))reader.readAsDataURL(file);else reader.readAsText(file);
};
function showLiterature(items){
  $('literature').replaceChildren();items.forEach(item=>{
    const card=document.createElement('article');card.className='literature-card';
    card.innerHTML='<h3>'+esc(item.title)+'</h3><p>'+esc((item.authors||[]).join(', '))+' '+esc(item.year||'')+' · '+esc(item.source)+'</p><p>'+esc(item.abstract||'')+'</p>';
    if(/^https?:\/\//i.test(item.url)){const a=document.createElement('a');a.href=item.url;a.target='_blank';a.rel='noreferrer';a.textContent='打开来源 ↗';card.append(a);}
    const save=document.createElement('button');save.className='secondary';save.textContent='保存资料';save.onclick=async()=>{try{await api('/api/store',{kind:'literature',name:item.title,content:item});save.textContent='已保存';save.disabled=true;}catch(e){save.textContent=e.message;}};card.append(save);$('literature').append(card);
    const makeCard=document.createElement('button');makeCard.className='secondary';makeCard.textContent='制作知识卡片';makeCard.onclick=()=>chooseCardSource(item);card.append(makeCard);
  });if(!items.length)$('literature').textContent='没有找到结果。';
}
$('searchForm').onsubmit=async event=>{event.preventDefault();$('search').disabled=true;try{const data=await api('/api/search',{query:$('searchQuery').value,limit:5});showLiterature(data.results);}catch(e){$('literature').textContent='搜索失败：'+e.message;}finally{$('search').disabled=false;}};
(async()=>{
  try{const health=await api('/api/health');$('connection').textContent='● 服务已连接';
    $('runtime').textContent=health.mode==='model'?health.model:'本地规则模式';
    $('modeNote').textContent=health.mode==='model'?'模型已连接，可调用图工具、存储器和文献检索。':'本地模式：支持基础图约束；复杂自然语言需配置模型 API。';
    $('profile').textContent=health.profile==='isolated-debug'?'隔离调试工作区 · 独立存储':'本地工作区';
    $('searchMode').textContent=health.search_mode==='offline-references'?'离线参考资料':'在线文献检索';
    if(state.session){try{const session=await api('/api/sessions/'+encodeURIComponent(state.session));showGraphs(session.graphs);$('taskStatus').textContent='已恢复本会话图集，可以追问“高亮图1和图2的识别码”。';}catch{state.session='';localStorage.removeItem('graph-agent-session');}}
  }catch(e){$('connection').textContent='连接失败';$('runtime').textContent=e.message;}
})();
