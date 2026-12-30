'use strict';
const cardScopes={metadata:'仅书目信息',abstract:'摘要',excerpt:'正文节选',full_text:'全文文本'};
const resultKinds={theorem:'定理',lemma:'引理',proposition:'命题',corollary:'推论',algorithm:'算法',experiment:'实验',conclusion:'结论',unavailable:'信息未取得'};
let pendingPaper=null;
function chooseCardSource(item){
  pendingPaper={title:item.title,authors:item.authors||[],url:item.url||'',text:item.abstract||'',content_level:item.abstract?'abstract':'metadata'};
  $('paperTitle').value=pendingPaper.title;$('paperURL').value=pendingPaper.url;$('paperText').value=pendingPaper.text;$('paperLevel').value=pendingPaper.content_level;
  $('knowledgeSkill').checked=true;$('paperNote').textContent='已选择检索来源；点击执行后仅为本次请求启用 skill。';
  $('prompt').value='请把所选文献整理成知识卡片，概括主要结果，并明确说明材料中没有提供的证明细节。';view('workspace');$('prompt').focus();
}
function cardRequestFields(){
  if(!$('knowledgeSkill').checked)return {};
  const source={title:$('paperTitle').value.trim(),url:$('paperURL').value.trim(),text:$('paperText').value,content_level:$('paperLevel').value,authors:[]};
  if(pendingPaper&&pendingPaper.title===source.title&&pendingPaper.url===source.url)source.authors=pendingPaper.authors;
  const fields={skill:'literature-knowledge-card'};
  if(source.title||source.url||source.text.trim())fields.literature_sources=[source];
  return fields;
}
function cardMarkdown(card){
  const lines=['# '+card.title,'','作者：'+(card.authors.join('、')||'未提供'),'','关键词：'+card.keywords.join('、'),'','## 摘要','',card.summary,'','## 主要结果',''];
  card.main_results.forEach(r=>lines.push('### '+(resultKinds[r.kind]||r.kind)+' · '+r.name,'','结论：'+r.statement,'','条件：'+r.conditions,'','证明思路：'+r.proof_idea,'','原文位置：'+r.source_location,''));
  lines.push('## 来源与阅读范围','','文献链接：'+(card.url||'未提供'),'','来源：'+card.source,'','阅读范围：'+(cardScopes[card.reading_scope]||card.reading_scope),'');
  if(card.limitations.length)lines.push('局限：'+card.limitations.join('；'),'');return lines.join('\n');
}
function showKnowledgeCards(cards){
  $('knowledgeOutput').hidden=false;$('empty').hidden=true;$('knowledgeCards').replaceChildren();
  cards.forEach(card=>{
    const node=document.createElement('article');node.className='knowledge-card panel';
    node.innerHTML='<h3>'+esc(card.title)+'</h3><p class="muted">作者：'+esc(card.authors.join('、')||'未提供')+'</p><p>关键词：'+esc(card.keywords.join('、'))+'</p><h4>摘要</h4><p>'+esc(card.summary)+'</p><h4>主要结果</h4>';
    card.main_results.forEach(r=>{const part=document.createElement('section');part.className='knowledge-result';part.innerHTML='<h5>'+esc(resultKinds[r.kind]||r.kind)+' · '+esc(r.name)+'</h5><p><b>结论：</b>'+esc(r.statement)+'</p><p><b>条件：</b>'+esc(r.conditions)+'</p><p><b>证明思路：</b>'+esc(r.proof_idea)+'</p><p class="muted">原文位置：'+esc(r.source_location)+'</p>';node.append(part);});
    const source=document.createElement('p');source.className='muted';source.textContent='来源：'+card.source+' · 阅读范围：'+(cardScopes[card.reading_scope]||card.reading_scope);node.append(source);
    if(/^https?:\/\//i.test(card.url)){const link=document.createElement('a');link.href=card.url;link.target='_blank';link.rel='noreferrer';link.textContent='文献链接 ↗';node.append(link);}else{const noLink=document.createElement('p');noLink.textContent='文献链接：未提供';node.append(noLink);}
    if(card.limitations.length){const note=document.createElement('p');note.className='muted';note.textContent='局限：'+card.limitations.join('；');node.append(note);}
    const actions=document.createElement('div');actions.className='actions';
    for(const [label,extension,content,type] of [['下载 Markdown','.md',cardMarkdown(card),'text/markdown;charset=utf-8'],['下载 JSON','.json',JSON.stringify(card,null,2),'application/json']]){const button=document.createElement('button');button.className='secondary';button.textContent=label;button.onclick=()=>download('knowledge-card-'+card.id+extension,content,type);actions.append(button);}
    const stored=document.createElement('p');stored.className='muted';stored.textContent='已保存到存储器：'+card.id;node.append(actions,stored);$('knowledgeCards').append(node);
  });
}
for(const id of ['kindFilter','artifactKind']){const option=document.createElement('option');option.value='knowledge_card';option.textContent='knowledge_card';$(id).append(option);}
