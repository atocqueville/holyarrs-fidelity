package main

import (
	"bytes"
	_ "embed"
	"html/template"
	"math"
	"sort"
	"strings"
	"time"
)

// scoreJS scores an episode in the page, the same way score.go does. See score.js.
//
//go:embed score.js
var scoreJS string

// The look follows HolyArrs itself: its design tokens (colours, radii, type) and its table
// (rounded card, sticky header, hover row). HolyArrs follows the system light/dark setting,
// and so does this page.
//
// The table is built on the server so the page still reads if scripts are blocked in the
// plugin frame. The script only adds sorting and the filters.
const pageHTML = `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>Fidelity</title>
<style>
:root{
--font:-apple-system,BlinkMacSystemFont,'SF Pro Text','Geist Variable','Geist',ui-sans-serif,system-ui,'Segoe UI',sans-serif;
--bg:#ffffff;--surface-1:#ffffff;--surface-2:#f2f2f4;--surface-3:#e9e9ec;
--line:rgb(0 0 0/8%);--line-strong:rgb(0 0 0/16%);
--text:#1d1d1f;--text-muted:#6e6e73;--text-faint:#8e8e93;
--accent:#e5352b;--ok:#248a3d;--wait:#b25000;--fail:#d70015;
--r-sm:6px;--r-btn:10px;--r-card:12px;--r-panel:16px;--r-pill:999px;
color-scheme:light}
@media(prefers-color-scheme:dark){:root{
--bg:#0b0b0c;--surface-1:#161618;--surface-2:#1e1e21;--surface-3:#2a2a2e;
--line:rgb(255 255 255/9%);--line-strong:rgb(255 255 255/18%);
--text:#f5f5f7;--text-muted:#a1a1a6;--text-faint:#7c7c80;
--accent:#ff453a;--ok:#30d158;--wait:#ffb340;--fail:#ff6961;
color-scheme:dark}}
*{box-sizing:border-box}
:root{--px:clamp(16px,3vw,32px);--title-w:26ch}
body{background:var(--bg);color:var(--text);font:400 14px/1.4 var(--font);letter-spacing:-.006em;margin:0;padding:0 var(--px) 48px}
.upd{flex:none;margin-left:auto;color:var(--text-muted);font-size:13px;white-space:nowrap}
@media(max-width:1250px){.upd{display:none}}
/* The search and filters stay under the top bar while the table scrolls, like the Films page. */
.bar{position:sticky;top:0;z-index:3;display:flex;flex-wrap:nowrap;align-items:center;gap:10px;margin:0 calc(-1*var(--px)) 4px;padding:16px var(--px);background:var(--bg);border-bottom:1px solid transparent;transition:border-color .15s}
.bar.stuck{border-bottom-color:var(--line)}
.pill{display:flex;align-items:center;gap:8px;background:var(--surface-1);border:1px solid var(--line-strong);border-radius:var(--r-panel);padding:0 14px;height:44px}
.pill svg{width:16px;height:16px;flex:none;stroke:var(--text-muted);fill:none;stroke-width:2;stroke-linecap:round}
.pill input,.pill select{background:transparent;color:var(--text);border:0;outline:0;font:inherit;min-width:0}
.pill.find{flex:1 1 0;min-width:150px}
/* The Movies / TV shows choice: two buttons left of the search. The chosen one has a red border and a red icon. */
.seg{display:flex;gap:6px;flex:none}
.seg button{all:unset;box-sizing:border-box;cursor:pointer;display:flex;align-items:center;gap:8px;height:44px;padding:0 16px;border:1px solid transparent;border-radius:var(--r-panel);background:var(--surface-2);color:var(--text-muted);font:500 14px/1 var(--font)}
.seg button svg{width:16px;height:16px;flex:none;stroke:currentColor;fill:none;stroke-width:2;stroke-linecap:round;stroke-linejoin:round}
.seg button:hover{color:var(--text)}
.seg button[aria-pressed=true]{border-color:var(--accent);color:var(--text)}
.seg button[aria-pressed=true] svg{stroke:var(--accent)}
.seg button:focus-visible{outline:2px solid var(--accent);outline-offset:2px}
.fl{display:contents}.fl[hidden],.card[hidden]{display:none}
@media(max-width:1180px){.seg button{padding:0 13px}.seg button span{display:none}}
.pill.find input{flex:1;width:0;min-width:0}
.pill:not(.find),.info{flex:none}
@media(max-width:767px){.bar{flex-wrap:wrap}.pill.find{flex-basis:100%}}
.pill select{cursor:pointer;padding-right:4px}
.pill:focus-within{border-color:var(--text-faint)}
.count{color:var(--text-muted);font-size:13px;white-space:nowrap;background:var(--surface-2);border-radius:var(--r-btn);padding:3px 8px}
.card{overflow-x:auto;overflow-y:hidden;border-radius:var(--r-card);background:var(--surface-1);box-shadow:0 0 0 1px var(--line)}
table{width:100%;border-collapse:separate;border-spacing:0;font-variant-numeric:tabular-nums}
th{background:var(--surface-1);border-bottom:1px solid var(--line);padding:0;text-align:left;white-space:nowrap}
th button{all:unset;box-sizing:border-box;display:flex;align-items:center;gap:6px;width:100%;padding:12px 14px;color:var(--text-muted);font:600 13px/1.35 var(--font);cursor:pointer}
th button:hover{color:var(--text)}th button:focus-visible{outline:2px solid var(--accent);outline-offset:-2px}
th .arrow{color:var(--accent);font-size:12px;visibility:hidden}
th[aria-sort] .arrow{visibility:visible}
th[aria-sort] button{color:var(--text)}
td{padding:11px 14px;border-bottom:1px solid var(--line);vertical-align:middle;white-space:nowrap}
tbody:last-child tr:last-child td{border-bottom:0}
tbody tr:hover td{background:var(--surface-2)}
td.n{white-space:nowrap}
td.film{font-weight:600;font-size:15px}
/* A show opens into its seasons, a season into its episodes: each level is indented and a little quieter. */
tr[data-x]{cursor:pointer}
.tg{all:unset;box-sizing:border-box;flex:none;width:16px;height:16px;display:grid;place-items:center;color:var(--text-muted);align-self:center}
.tg svg{width:14px;height:14px;stroke:currentColor;fill:none;stroke-width:2.2;stroke-linecap:round;stroke-linejoin:round;transition:transform .12s}
.tg[aria-expanded=true] svg{transform:rotate(90deg)}
.tg:focus-visible{outline:2px solid var(--accent);border-radius:4px}
.lv1 td,.lv2 td{background:rgb(127 127 127/6%)}
.lv2 td{background:rgb(127 127 127/10%);color:var(--text-muted)}
.lv1 td.film{font-weight:500;font-size:14px}
.lv2 td.film{font-weight:400;font-size:13px}
.lv1 .ft{padding-left:22px}.lv2 .ft{padding-left:44px}
tr[hidden]{display:none}
.msg td{color:var(--text-muted)}
/* One line per row. A long title is cut with an ellipsis (the year stays), as is the reason in the last column. */
.ft{display:flex;align-items:baseline;gap:6px;max-width:var(--title-w)}
.ft .t{min-width:0;overflow:hidden;text-overflow:ellipsis}
.ft .y{flex:none;color:var(--text-muted);font-weight:400}
td.why{width:100%;max-width:0;min-width:14ch;overflow:hidden;text-overflow:ellipsis;color:var(--text-muted)}
td.why b{color:var(--text);font-weight:500;margin-right:8px}
/* The pill is pulled left by its own padding, so the digits start where the column title starts. */
.score{display:inline-block;min-width:3.2ch;margin-left:-9px;text-align:left;border-radius:var(--r-pill);padding:2px 9px;font-weight:700;background:var(--surface-2)}
.low{color:var(--fail)}.mid{color:var(--wait)}.hi{color:var(--ok)}
.empty{display:none;text-align:center;color:var(--text-muted);padding:28px}
dialog{width:min(760px,calc(100vw - 32px));max-height:calc(100vh - 48px);overflow-x:hidden;overflow-y:auto;border:0;border-radius:var(--r-panel);background:var(--surface-1);color:var(--text);box-shadow:0 0 0 1px var(--line-strong),0 24px 60px rgb(0 0 0/40%);padding:20px 22px 22px}
dialog::backdrop{background:rgb(0 0 0/55%)}
.mh{display:flex;justify-content:space-between;align-items:center;gap:12px;margin:0 0 6px}
#how h2{font:700 18px/1.2 var(--font);letter-spacing:-.01em;margin:0}
#how .lead{margin:0 0 14px;color:var(--text-muted)}
#how .lead b{color:var(--text);font-weight:600}
.x{all:unset;box-sizing:border-box;width:32px;height:32px;display:grid;place-items:center;border-radius:var(--r-btn);color:var(--text-muted);cursor:pointer}
.x:hover{background:var(--surface-2);color:var(--text)}.x:focus-visible{outline:2px solid var(--accent)}
.info{all:unset;box-sizing:border-box;cursor:pointer;display:grid;place-items:center;width:44px;height:44px;border-radius:var(--r-panel);background:var(--surface-1);border:1px solid var(--line-strong);color:var(--text-muted)}
.info:hover{color:var(--text)}.info:focus-visible{outline:2px solid var(--accent)}
.info svg{width:18px;height:18px;stroke:currentColor;fill:none;stroke-width:2;stroke-linecap:round}
.grid{display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:12px}
@media(max-width:800px){.grid{grid-template-columns:minmax(0,1fr)}}
.foot{margin:14px 0 0;color:var(--text-muted);font-size:12px}
.blk{background:var(--surface-2);border-radius:var(--r-btn);padding:12px 14px;min-width:0}
.blk h3{font:600 13px/1.3 var(--font);margin:0 0 8px;display:flex;justify-content:space-between;gap:8px}
.blk h3 i{font-style:normal;color:var(--text-muted);font-weight:500}
.blk ol{margin:0;padding-left:18px;color:var(--text-muted);font-size:13px;line-height:1.5}
.blk p{margin:8px 0 0;color:var(--text-muted);font-size:12px;line-height:1.5}
.kv{width:100%;border-collapse:collapse;font-size:13px}
.blk .kv{margin-top:10px}
.kv td{padding:3px 0;border:0;background:none!important;color:var(--text-muted);white-space:normal}
.kv td:last-child{white-space:nowrap;padding-left:12px;text-align:right;color:var(--text);font-weight:600;font-variant-numeric:tabular-nums}
@media(max-width:767px){.hide-phone{display:none}}
</style></head><body>
<div class="bar">
<div class="seg" id="seg" role="group" aria-label="Library">
<button type="button" data-k="movie" aria-pressed="true" title="Movies"><svg viewBox="0 0 24 24"><rect x="3" y="4" width="18" height="16" rx="2"/><path d="M7 4v16M17 4v16M3 9h4M3 15h4M17 9h4M17 15h4"/></svg><span>Movies</span></button>
<button type="button" data-k="show" aria-pressed="false" title="TV shows"><svg viewBox="0 0 24 24"><rect x="3" y="5" width="18" height="12" rx="2"/><path d="M8 21h8M12 17v4"/></svg><span>TV shows</span></button>
</div>
<label class="pill find"><svg viewBox="0 0 24 24"><circle cx="11" cy="11" r="7"/><path d="m20 20-3.5-3.5"/></svg>
<input id="q" type="search" placeholder="Search" aria-label="Search"><span class="count" id="count">{{.Movies.Count}} movies</span></label>
{{range .Kinds}}<span class="fl" data-kind="{{.Kind}}"{{if .Hidden}} hidden{{end}}>
<label class="pill"><select data-f="r" aria-label="Resolution"><option value="">All resolutions</option>{{range .Res}}<option value="{{.Value}}">{{.Label}} ({{.N}})</option>{{end}}</select></label>
<label class="pill"><select data-f="v" aria-label="Video codec"><option value="">All video codecs</option>{{range .Video}}<option value="{{.Value}}">{{.Label}} ({{.N}})</option>{{end}}</select></label>
<label class="pill"><select data-f="a" aria-label="Audio codec"><option value="">All audio codecs</option>{{range .Audio}}<option value="{{.Value}}">{{.Label}} ({{.N}})</option>{{end}}</select></label>
</span>{{end}}
<button type="button" class="info" id="open" aria-label="How the score is calculated" title="How the score is calculated"><svg viewBox="0 0 24 24"><circle cx="12" cy="12" r="9"/><path d="M12 11v5M12 8h.01"/></svg></button>
<span class="upd">Updated <time class="ts" datetime="{{.AtISO}}">{{.At}}</time></span>
</div>
{{range .Kinds}}<div class="card" data-kind="{{.Kind}}"{{if .Hidden}} hidden{{end}}><table><thead><tr>
<th data-k="s"><button type="button">{{.Title}} <span class="arrow">↑</span></button></th>
<th data-k="n" class="n" aria-sort="ascending"><button type="button">Score <span class="arrow">↑</span></button></th>
{{if eq .Kind "show"}}<th data-k="n" class="n"><button type="button">Episodes <span class="arrow">↑</span></button></th>
{{end}}<th data-k="n" class="n"><button type="button">Res <span class="arrow">↑</span></button></th>
<th data-k="s" class="hide-phone"><button type="button">Video <span class="arrow">↑</span></button></th>
<th data-k="s" class="hide-phone"><button type="button">Audio <span class="arrow">↑</span></button></th>
<th data-k="n" class="n hide-phone"><button type="button">Mbit/s <span class="arrow">↑</span></button></th>
<th data-k="n" class="n"><button type="button">Size <span class="arrow">↑</span></button></th>
<th data-k="s" class="hide-phone"><button type="button">What holds it back <span class="arrow">↑</span></button></th>
</tr></thead>
{{$kind := .Kind}}{{range .Groups}}<tbody>{{range .}}<tr class="lv{{.Lvl}}" data-res="{{.Res}}" data-video="{{.Video}}" data-audio="{{.Audio}}" data-id="{{.RowID}}"{{if and (eq .Lvl 0) (eq $kind "show")}} data-title="{{.ID}}" data-year="{{.Year}}" data-rt="{{.Runtime}}"{{end}}{{if eq .Lvl 1}} data-season="{{.Season}}"{{end}}{{if .Parent}} data-p="{{.Parent}}" hidden{{end}}{{if .Open}} data-x{{end}}>
<td class="film" data-v="{{.Name}}"><div class="ft">{{if .Open}}<button type="button" class="tg" aria-expanded="false" aria-label="Show {{.Kids}}"><svg viewBox="0 0 24 24"><path d="m9 6 6 6-6 6"/></svg></button>{{end}}<span class="t" title="{{.Name}}">{{.Name}}</span>{{if .Year}}<span class="y">{{.Year}}</span>{{end}}</div></td>
<td class="n" data-v="{{.Score}}"><span class="score {{cls .Note}}">{{.Score}}</span></td>
{{if eq $kind "show"}}<td class="n" data-v="{{.Episodes}}">{{if .Episodes}}{{.Episodes}}{{end}}</td>
{{end}}<td class="n" data-v="{{.Res}}">{{.ResLabel}}</td>
<td class="hide-phone" data-v="{{vlabel .Video}}">{{vlabel .Video}}</td>
<td class="hide-phone" data-v="{{alabel .Audio}}">{{alabel .Audio}} {{.Chans}}</td>
<td class="n hide-phone" data-v="{{.Mbps}}">{{printf "%.1f" .Mbps}}</td>
<td class="n" data-v="{{.GB}}">{{printf "%.1f" .GB}} GB</td>
<td class="why hide-phone" data-v="{{.Limit.Short}}" title="{{.Limit.Head}}. {{.Limit.Detail}}"><b>{{.Why}}</b>{{.Limit.Detail}}</td>
</tr>
{{end}}</tbody>{{end}}</table>
<div class="empty" data-empty>No {{.Noun}} matches.</div></div>{{end}}
<dialog id="how" aria-label="How the score is calculated">
<div class="mh"><h2>How the score is calculated</h2><button type="button" class="x" id="close" aria-label="Close">✕</button></div>
<p class="lead">Every file is scored out of 100: <b>85% video</b> and <b>15% audio</b>. A TV show gets the average score of its episodes.</p>
<div class="grid">
<div class="blk"><h3>Video <i>85%</i></h3>
<ol><li>Take the total bitrate, minus the audio.</li><li>Multiply it by the codec's efficiency.</li><li>Compare it with the reference bitrate for the resolution.</li></ol>
<table class="kv"><tr><td>AV1</td><td>×1.8</td></tr><tr><td>HEVC</td><td>×1.5</td></tr><tr><td>VP9</td><td>×1.3</td></tr><tr><td>H.264</td><td>×1.0</td></tr></table></div>
<div class="blk"><h3>Reference bitrate</h3>
<table class="kv"><tr><td>4K</td><td>9 Mbit/s</td></tr><tr><td>1080p</td><td>3.5 Mbit/s</td></tr><tr><td>720p</td><td>2 Mbit/s</td></tr><tr><td>480p</td><td>1 Mbit/s</td></tr></table>
<p>Lowered for older films, which need less: ×0.8 up to 1985, ×0.6 up to 1965. The curve levels off near the top, with a cap per resolution: 4K 100, 1080p 95, 720p 70, 480p 50.</p></div>
<div class="blk"><h3>Audio <i>15%</i></h3>
<table class="kv"><tr><td>Lossless (TRUEHD, DTS-HD, FLAC)</td><td>100</td></tr><tr><td>EAC3</td><td>85</td></tr><tr><td>DTS, OPUS</td><td>80</td></tr><tr><td>AC3</td><td>75</td></tr><tr><td>AAC</td><td>70</td></tr><tr><td>Other</td><td>65</td></tr></table>
<p>7.1 adds 5. Lossy stereo scores 60 (75 up to 1980), mono 40 (70 up to 1950).</p></div>
</div>
<p class="foot">Scores updated <time class="ts" datetime="{{.AtISO}}">{{.At}}</time></p>
</dialog>
<script>{{.ScoreJS}}</script>
<script>
(function(){
var q=document.getElementById('q'),cnt=document.getElementById('count'),seg=document.getElementById('seg'),
nouns={movie:['movie','movies'],show:['show','shows']},kinds={},cur='movie';
// The episodes are not in the page: the first time a season opens, the page asks HolyArrs for the show's
// episodes through the bridge (a message to the parent window, answered with the same id), scores them
// here and keeps the rows of every season of that show. The bridge works as long as the page is open,
// unlike the address the page itself was loaded from.
var pend={},seq=0,loaded={};
window.addEventListener('message',function(e){if(e.source!==parent||parent===window)return;var d=e.data;
if(!d||typeof d.id!=='number'||!pend[d.id])return;var p=pend[d.id];delete pend[d.id];clearTimeout(p.t);p.done(d);});
function bridge(path){return new Promise(function(done,fail){
if(parent===window){fail({none:true});return;}
var id=++seq;pend[id]={done:done,t:setTimeout(function(){delete pend[id];fail({none:true});},60000)};
parent.postMessage({id:id,method:'GET',path:path},'*');});}
function loadShow(head){var id=head.dataset.title;if(loaded[id])return loaded[id];
loaded[id]=bridge('/api/v1/titles/'+encodeURIComponent(id)+'/episodes?files=1').then(function(r){
if(r.status!==200)throw {status:r.status};
var by={};Fidelity.episodeRows((r.body&&r.body.episodes)||[],{year:+head.dataset.year||0,runtime:+head.dataset.rt||0}).forEach(function(x){(by[x.season]=by[x.season]||[]).push(x);});
return by;}).catch(function(err){delete loaded[id];throw err;});
return loaded[id];}
function td(cls,text){var c=document.createElement('td');if(cls)c.className=cls;if(text!=null)c.textContent=text;return c;}
function codec(c){return c==='h264'?'H.264':c==='dtshd'?'DTS-HD':c.toUpperCase();}
function epRow(r,pid){var tr=document.createElement('tr');tr.className='lv2';tr.dataset.p=pid;
var film=td('film'),ft=document.createElement('div'),name=document.createElement('span');ft.className='ft';name.className='t';name.textContent=name.title=r.film;ft.appendChild(name);film.appendChild(ft);
var n=Math.round(r.note*10),sc=document.createElement('span'),sd=td('n');sc.className='score '+(r.note<5?'low':r.note<7?'mid':'hi');sc.textContent=n;sd.appendChild(sc);
var why=td('why hide-phone'),b=document.createElement('b');b.textContent=r.limit.short.charAt(0).toUpperCase()+r.limit.short.slice(1);why.title=r.limit.head+'. '+r.limit.detail;why.appendChild(b);why.appendChild(document.createTextNode(r.limit.detail));
[film,sd,td('n'),td('n',r.res>=2160?'4K':r.res+'p'),td('hide-phone',codec(r.video)),td('hide-phone',codec(r.audio)+' '+r.chans),td('n hide-phone',r.mbps.toFixed(1)),td('n',r.gb.toFixed(1)+' GB'),why].forEach(function(c){tr.appendChild(c);});
return tr;}
function say(row,cols,text){var tr=document.createElement('tr'),c=td('',text);tr.className='lv2 msg';tr.dataset.p=row.dataset.id;c.colSpan=cols;tr.appendChild(c);return tr;}
function fill(row,tg,cols){
if(row.dataset.loaded==='1'){Array.prototype.forEach.call(row.parentNode.rows,function(k){if(k.dataset.p===row.dataset.id)k.hidden=false;});return;}
if(row.dataset.loading==='1')return;
Array.prototype.forEach.call(row.parentNode.rows,function(k){if(k.dataset.p===row.dataset.id)k.remove();});
row.dataset.loading='1';var msg=say(row,cols,'Loading episodes…');row.after(msg);
loadShow(row.parentNode.rows[0]).then(function(by){delete row.dataset.loading;msg.remove();
var prev=row;(by[row.dataset.season]||[]).forEach(function(r){var tr=epRow(r,row.dataset.id);tr.hidden=tg.getAttribute('aria-expanded')!=='true';prev.after(tr);prev=tr;});
row.dataset.loaded='1';},function(err){delete row.dataset.loading;
msg.textContent=err&&err.status===403?'Can\u2019t load the episodes: HolyArrs refused the request (the plugin needs the library.read permission, and you the right to see the library).':
err&&err.status?'Can\u2019t load the episodes: HolyArrs answered '+err.status+'.':'Can\u2019t load the episodes: HolyArrs did not answer.';
msg.hidden=tg.getAttribute('aria-expanded')!=='true';});}
// A group is one <tbody>: a movie, or a show with its season and episode rows. Its first row is the one that counts.
function setup(kind){
var card=document.querySelector('.card[data-kind="'+kind+'"]'),fl=document.querySelector('.fl[data-kind="'+kind+'"]'),
t=card.querySelector('table'),ths=t.tHead.rows[0].cells,
r=fl.querySelector('[data-f=r]'),v=fl.querySelector('[data-f=v]'),a=fl.querySelector('[data-f=a]'),empty=card.querySelector('[data-empty]'),n=t.tBodies.length;
function groups(){return Array.prototype.slice.call(t.tBodies);}
function filter(){var s=q.value.toLowerCase(),res=r.value,vc=v.value,ac=a.value;n=0;
groups().forEach(function(g){var x=g.rows[0];
var ok=(!s||g.textContent.toLowerCase().indexOf(s)>-1)&&(!res||x.dataset.res===res)&&(!vc||x.dataset.video===vc)&&(!ac||x.dataset.audio===ac);
g.style.display=ok?'':'none';if(ok)n++;});
empty.style.display=n?'none':'block';count();}
function count(){cnt.textContent=n+' '+nouns[kind][n===1?0:1];}
r.onchange=v.onchange=a.onchange=filter;
function sortBy(c,asc){var num=ths[c].dataset.k==='n';
var gs=groups();
gs.sort(function(a,z){var A=a.rows[0].cells[c].dataset.v,Z=z.rows[0].cells[c].dataset.v;
var d=num?(parseFloat(A)||0)-(parseFloat(Z)||0):A.localeCompare(Z,undefined,{numeric:true,sensitivity:'base'});
return asc?d:-d});
gs.forEach(function(x){t.appendChild(x)});
Array.prototype.forEach.call(ths,function(h,i){var a=h.querySelector('.arrow');
if(i===c){h.setAttribute('aria-sort',asc?'ascending':'descending');a.textContent=asc?'↑':'↓';}
else{h.removeAttribute('aria-sort');}});}
Array.prototype.forEach.call(ths,function(th,c){th.querySelector('button').onclick=function(){
var asc=th.getAttribute('aria-sort')==='ascending'?false:th.getAttribute('aria-sort')==='descending'?true:(th.dataset.k==='s'||c===1);
sortBy(c,asc);};});
sortBy(1,true);
// Opening a row shows the rows right under it (its data-p is the row's data-id); closing it closes everything below.
function kids(row){if(!row.dataset.id)return [];return Array.prototype.filter.call(row.parentNode.rows,function(x){return x.dataset.p===row.dataset.id;});}
function shut(row){var tg=row.querySelector('.tg');if(tg)tg.setAttribute('aria-expanded','false');kids(row).forEach(function(k){k.hidden=true;shut(k);});}
t.addEventListener('click',function(e){var row=e.target.closest('tr[data-x]');if(!row||!t.contains(row))return;
var tg=row.querySelector('.tg'),open=tg.getAttribute('aria-expanded')!=='true';
if(!open){shut(row);return;}
tg.setAttribute('aria-expanded','true');
if(row.dataset.season===undefined){kids(row).forEach(function(k){k.hidden=false;});}else{fill(row,tg,ths.length);}});
kinds[kind]={card:card,fl:fl,filter:filter,count:count};}
setup('movie');setup('show');kinds.movie.count();
q.oninput=function(){kinds[cur].filter();};
Array.prototype.forEach.call(seg.querySelectorAll('button'),function(btn){btn.onclick=function(){
cur=btn.dataset.k;
Array.prototype.forEach.call(seg.querySelectorAll('button'),function(x){x.setAttribute('aria-pressed',x===btn?'true':'false');});
for(var k in kinds){kinds[k].card.hidden=k!==cur;kinds[k].fl.hidden=k!==cur;}
kinds[cur].filter();window.scrollTo(0,0);};});
Array.prototype.forEach.call(document.querySelectorAll('time.ts'),function(e){var d=new Date(e.getAttribute('datetime'));
if(!isNaN(d))e.textContent=d.toLocaleString(undefined,{dateStyle:'medium',timeStyle:'short'});});
var dlg=document.getElementById('how');
document.getElementById('open').onclick=function(){dlg.showModal();};
document.getElementById('close').onclick=function(){dlg.close();};
dlg.addEventListener('click',function(e){if(e.target===dlg)dlg.close();});
var bar=document.querySelector('.bar');
function stick(){bar.classList.toggle('stuck',window.scrollY>0);}
window.addEventListener('scroll',stick,{passive:true});stick();
})();
</script>
</body></html>
`

// codecLabel writes a codec in capitals, with the usual dashes and dots.
func codecLabel(c string) string {
	switch c {
	case "h264":
		return "H.264"
	case "dtshd":
		return "DTS-HD"
	}
	return strings.ToUpper(c)
}

var pageTmpl = template.Must(template.New("page").Funcs(template.FuncMap{
	"vlabel": codecLabel,
	"alabel": codecLabel,
	"cls": func(n float64) string {
		switch {
		case n < 5:
			return "low"
		case n < 7:
			return "mid"
		default:
			return "hi"
		}
	},
}).Parse(pageHTML))

type pageRow struct {
	Row
	Name     string
	ResLabel string
	Why      string // what holds the score back, in two or three words
	Score    int    // the note out of 10, times 10
	Lvl      int    // 0 for a movie or a show, 1 for a season, 2 for an episode
	RowID    string // names a row that can open
	Parent   string // the RowID of the row this one opens under, empty for a movie or a show
	Open     bool   // the row can open into the rows under it
	Kids     string // what it opens into, "seasons" or "episodes"
}

// kindPage is what the page needs to draw one table: the rows and the filters built from them.
// Each group is a movie, or a show followed by its seasons and their episodes.
type kindPage struct {
	Kind, Title, Noun string
	Hidden            bool
	Count             int
	Groups            [][]pageRow
	Res, Video, Audio []opt
}

func newPageRow(r Row, lvl int, id, parent string) pageRow {
	pr := pageRow{Row: r, Name: r.Film, ResLabel: resLabel(r.Res), Score: int(math.Round(r.Note * 10)), Why: upperFirst(r.Limit.Short), Lvl: lvl, Parent: parent}
	if n := len(r.Film) - len(yearSuffix(r)); n > 0 && r.Film[n:] == yearSuffix(r) {
		pr.Name = r.Film[:n]
	}
	if len(r.Children) > 0 || lvl == 1 { // a show opens into its seasons, a season into its episodes
		pr.Open, pr.RowID = true, id
		pr.Kids = "seasons"
		if lvl == 1 {
			pr.Kids = "episodes"
		}
	}
	return pr
}

func newKindPage(kind, title, noun string, hidden bool, src []Row) kindPage {
	src = append([]Row(nil), src...)
	sort.SliceStable(src, func(a, b int) bool { return src[a].Note < src[b].Note })
	k := kindPage{Kind: kind, Title: title, Noun: noun, Hidden: hidden, Count: len(src)}
	var heads []pageRow
	for i, r := range src {
		id := "g" + itoa(i)
		head := newPageRow(r, 0, id, "")
		heads = append(heads, head)
		group := []pageRow{head}
		for j, sr := range r.Children {
			sid := id + "s" + itoa(j)
			group = append(group, newPageRow(sr, 1, sid, id))
		}
		k.Groups = append(k.Groups, group)
	}
	k.Res, k.Video, k.Audio = options(heads)
	return k
}

// RenderPage builds the page for a snapshot: the movies first, the TV shows behind the selector.
func RenderPage(s *Snapshot) ([]byte, error) {
	movies := newKindPage("movie", "Movie", "movie", false, s.Rows)
	shows := newKindPage("show", "Show", "show", true, s.Shows)
	var buf bytes.Buffer
	err := pageTmpl.Execute(&buf, map[string]any{
		"At": s.At.Format("2006-01-02 15:04 UTC"), "AtISO": s.At.UTC().Format(time.RFC3339),
		"Movies": movies, "Kinds": []kindPage{movies, shows}, "ScoreJS": template.JS(scoreJS),
	})
	return buf.Bytes(), err
}

func yearSuffix(r Row) string {
	if r.Year == 0 {
		return ""
	}
	return " (" + itoa(r.Year) + ")"
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [12]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

func resLabel(res int) string {
	if res >= 2160 {
		return "4K"
	}
	return itoa(res) + "p"
}

// opt is one choice of a filter: what the rows carry, how it reads and how many movies have it.
type opt struct {
	Value, Label string
	N            int
}

// options lists the resolutions, video codecs and audio codecs the library really has, so the
// filters never offer a choice with no movie behind it. Resolutions go from the highest down,
// codecs from the most common.
func options(rows []pageRow) (res, video, audio []opt) {
	count := func(key func(pageRow) (string, string)) []opt {
		idx := map[string]int{}
		var out []opt
		for _, r := range rows {
			v, l := key(r)
			if v == "" {
				continue
			}
			if i, ok := idx[v]; ok {
				out[i].N++
			} else {
				idx[v] = len(out)
				out = append(out, opt{Value: v, Label: l, N: 1})
			}
		}
		return out
	}
	res = count(func(r pageRow) (string, string) { return itoa(r.Res), r.ResLabel })
	sort.SliceStable(res, func(a, b int) bool { return atoi(res[a].Value) > atoi(res[b].Value) })
	byCount := func(o []opt) {
		sort.SliceStable(o, func(a, b int) bool {
			if o[a].N != o[b].N {
				return o[a].N > o[b].N
			}
			return o[a].Label < o[b].Label
		})
	}
	video = count(func(r pageRow) (string, string) { return r.Video, codecLabel(r.Video) })
	audio = count(func(r pageRow) (string, string) { return r.Audio, codecLabel(r.Audio) })
	byCount(video)
	byCount(audio)
	return res, video, audio
}

func atoi(s string) int {
	n := 0
	for _, c := range s {
		n = n*10 + int(c-'0')
	}
	return n
}

func upperFirst(s string) string {
	if s == "" {
		return s
	}
	r := []rune(s)
	return strings.ToUpper(string(r[0])) + string(r[1:])
}
