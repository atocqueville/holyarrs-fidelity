package main

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"html/template"
	"sort"
	"strconv"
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
/* When the scores were calculated: above the table, so it scrolls with it. */
.upd{margin:0 0 10px;color:var(--text-muted);font-size:13px}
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
/* Under 960 px (a phone, or a narrow window) everything stays on one line: the two buttons, the search, then the info and refresh buttons. The filters are left out. */
@media(max-width:959px){.bar{gap:8px}.pill.find{min-width:0;padding:0 12px}.pill.find .count,.fl{display:none}}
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
tr[data-x],tr[data-to]{cursor:pointer}
/* A movie or an episode opens its page in the library: its name is the control, the whole row answers the click. */
.lk{all:unset;box-sizing:border-box;min-width:0;overflow:hidden;text-overflow:ellipsis;cursor:pointer}
.lk:hover,.lk:focus-visible{text-decoration:underline}
.lk:focus-visible{outline:2px solid var(--accent);outline-offset:2px;border-radius:3px}
.toast{position:fixed;left:50%;bottom:20px;transform:translateX(-50%);z-index:5;max-width:90vw;background:var(--surface-3);color:var(--text);border:1px solid var(--line-strong);border-radius:var(--r-btn);padding:10px 14px;font-size:13px}
.toast[hidden]{display:none}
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
dialog{width:min(1080px,calc(100vw - 32px));max-height:calc(100vh - 32px);overflow-x:hidden;overflow-y:auto;border:0;border-radius:var(--r-panel);background:var(--surface-1);color:var(--text);box-shadow:0 0 0 1px var(--line-strong),0 24px 60px rgb(0 0 0/40%);padding:26px 30px 30px}
dialog::backdrop{background:rgb(0 0 0/55%)}
.mh{display:flex;justify-content:space-between;align-items:center;gap:12px;margin:0 0 6px}
#how h2{font:700 20px/1.2 var(--font);letter-spacing:-.01em;margin:0}
#how .lead{margin:0 0 18px;font-size:14px;color:var(--text-muted)}
#how .lead b{color:var(--text);font-weight:600}
.x{all:unset;box-sizing:border-box;width:32px;height:32px;display:grid;place-items:center;border-radius:var(--r-btn);color:var(--text-muted);cursor:pointer}
.x:hover{background:var(--surface-2);color:var(--text)}.x:focus-visible{outline:2px solid var(--accent)}
.info{all:unset;box-sizing:border-box;cursor:pointer;display:grid;place-items:center;width:44px;height:44px;border-radius:var(--r-panel);background:var(--surface-1);border:1px solid var(--line-strong);color:var(--text-muted)}
.info:hover{color:var(--text)}.info:focus-visible{outline:2px solid var(--accent)}
.info svg{width:18px;height:18px;stroke:currentColor;fill:none;stroke-width:2;stroke-linecap:round;stroke-linejoin:round}
.info[disabled]{cursor:progress}
.info.spin svg{animation:spin 1s linear infinite}
@keyframes spin{to{transform:rotate(360deg)}}
@media(prefers-reduced-motion:reduce){.info.spin svg{animation:none}}
.grid{display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:16px}
.grid+.grid{margin-top:16px}
.grid.two{grid-template-columns:repeat(2,minmax(0,1fr))}
#how .blk{padding:16px 18px}
@media(max-width:800px){.grid,.grid.two{grid-template-columns:minmax(0,1fr)}}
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
<button type="button" class="info" id="again" aria-label="Refresh the scores" title="Refresh the scores"><svg viewBox="0 0 24 24"><path d="M21 12a9 9 0 0 0-9-9 9.75 9.75 0 0 0-6.74 2.74L3 8"/><path d="M3 3v5h5"/><path d="M3 12a9 9 0 0 0 9 9 9.75 9.75 0 0 0 6.74-2.74L21 16"/><path d="M16 16h5v5"/></svg></button>
</div>
<p class="upd">Scores updated <time class="ts" datetime="{{.AtISO}}">{{.At}}</time> · {{if .AutoNext}}Next scan <time class="ts" datetime="{{.NextISO}}">{{.Next}}</time>{{else}}Next scan when the page is opened after <time class="ts" datetime="{{.NextISO}}">{{.Next}}</time>{{end}}</p>
{{range .Kinds}}<div class="card" data-kind="{{.Kind}}"{{if .Hidden}} hidden{{end}}><table><thead><tr>
<th data-k="s" data-col="film"><button type="button">{{.Title}} <span class="arrow">↑</span></button></th>
<th data-k="n" data-col="note" class="n" aria-sort="ascending"><button type="button">Score <span class="arrow">↑</span></button></th>
{{if eq .Kind "show"}}<th data-k="n" data-col="ep" class="n"><button type="button">Episodes <span class="arrow">↑</span></button></th>
{{end}}<th data-k="n" data-col="res" class="n"><button type="button">Res <span class="arrow">↑</span></button></th>
<th data-k="s" data-col="video" class="hide-phone"><button type="button">Video <span class="arrow">↑</span></button></th>
<th data-k="s" data-col="audio" class="hide-phone"><button type="button">Audio <span class="arrow">↑</span></button></th>
<th data-k="n" data-col="mbps" class="n hide-phone"><button type="button">Mbit/s <span class="arrow">↑</span></button></th>
<th data-k="n" data-col="gb" class="n"><button type="button">Size <span class="arrow">↑</span></button></th>
<th data-k="s" data-col="why" class="hide-phone"><button type="button">What holds it back <span class="arrow">↑</span></button></th>
</tr></thead></table>
<div data-sentinel></div>
<div class="empty" data-empty>No {{.Noun}} matches.</div></div>{{end}}
<div class="toast" id="toast" role="status" hidden></div>
<dialog id="how" aria-label="How the score is calculated">
<div class="mh"><h2>How the score is calculated</h2><button type="button" class="x" id="close" aria-label="Close">✕</button></div>
<p class="lead">Every file is scored out of 100: <b>85% video</b> and <b>15% audio</b>. A TV show gets the average score of its episodes.</p>
<div class="grid">
<div class="blk"><h3>Video <i>85%</i></h3>
<ol><li>Take the total bitrate, minus the audio.</li><li>Multiply it by the codec's efficiency.</li><li>Compare it with the reference bitrate for the resolution.</li></ol>
<p>10-bit counts for 10% more: the codec's efficiency is multiplied by 1.1 for 10 and 12 bits a colour. A file that does not say stays at 8 bits.</p>
<table class="kv"><tr><td>AV1</td><td>×1.8</td></tr><tr><td>HEVC</td><td>×1.5</td></tr><tr><td>VP9</td><td>×1.3</td></tr><tr><td>H.264</td><td>×1.0</td></tr></table></div>
<div class="blk"><h3>Reference bitrate</h3>
<table class="kv"><tr><td>4K</td><td>5.5 Mbit/s</td></tr><tr><td>1080p</td><td>3.5 Mbit/s</td></tr><tr><td>720p</td><td>2 Mbit/s</td></tr><tr><td>480p</td><td>1 Mbit/s</td></tr></table>
<p>Raised in proportion for more than 24 images a second, up to ×2.5 at 60. Lowered for older films, which need less: ×0.8 up to 1985, ×0.6 up to 1965. The curve levels off near the top, with a cap per resolution: 4K 100, 1080p 95, 720p 70, 480p 50.</p></div>
<div class="blk"><h3>Audio <i>15%</i></h3>
<table class="kv"><tr><td>Lossless (TRUEHD, DTS-HD, FLAC)</td><td>100</td></tr><tr><td>EAC3</td><td>85</td></tr><tr><td>DTS, OPUS</td><td>80</td></tr><tr><td>AC3</td><td>75</td></tr><tr><td>AAC</td><td>70</td></tr><tr><td>Other</td><td>65</td></tr></table>
<p>7.1 adds 5. Lossy stereo scores 60 (75 up to 1980), mono 40 (70 up to 1950).</p></div>
</div>
<div class="grid two">
<div class="blk"><h3>Home card</h3>
<p>The big figure is the average of every file: a movie counts for 1 and so does each episode, so a long show weighs more than a single film. A movie that is only downloading is not counted. Under it, the date of the last reading of the library.</p></div>
<div class="blk"><h3>Keeping it up to date</h3>
<p>The scores are worked out when the page opens, from a fresh reading of the library when the last one is more than 15 minutes old. The Home card also follows every reading, and one is made on its own every 6 hours. The refresh button next to this one reads the library again right now, whatever the age of the last reading, and starts the 15 minutes and the 6 hours over. Click a movie or an episode to open its page in the library.</p></div>
</div>
</dialog>
<script type="application/json" id="data">{{.Data}}</script>
<script>{{.ScoreJS}}</script>
<script>
(function(){
// The page carries the movies as small records (name, year, size, running time, codecs) and the shows with their
// seasons, already scored. It scores the movies and builds the table here, a hundred groups at a time, as you
// scroll: a library of tens of thousands of movies would not fit in a page of finished rows.
var D=JSON.parse(document.getElementById('data').textContent),CHUNK=100,coll=new Intl.Collator(undefined,{numeric:true,sensitivity:'base'}),
q=document.getElementById('q'),cnt=document.getElementById('count'),seg=document.getElementById('seg'),
nouns={movie:['movie','movies'],show:['show','shows']},COLS={movie:['film','note','res','video','audio','mbps','gb','why'],show:['film','note','ep','res','video','audio','mbps','gb','why']},
NUM={note:1,ep:1,res:1,mbps:1,gb:1},kinds={},cur='movie';
function codec(c){return c==='h264'?'H.264':c==='dtshd'?'DTS-HD':String(c).toUpperCase();}
function resLabel(r){return r>=2160?'4K':r+'p';}
function td(cls,text){var c=document.createElement('td');if(cls)c.className=cls;if(text!=null)c.textContent=text;return c;}

// The episodes of a show are read when one of its seasons opens, through the page bridge (a message to the parent
// window, answered with the same id). It works as long as the page is open, unlike the address the page was loaded from.
var pend={},seq=0;
window.addEventListener('message',function(e){if(e.source!==parent||parent===window)return;var d=e.data;
if(!d||typeof d.id!=='number'||!pend[d.id])return;var p=pend[d.id];delete pend[d.id];clearTimeout(p.t);p.done(d);});
function bridge(path){return new Promise(function(done,fail){
if(parent===window){fail({none:true});return;}
var id=++seq;pend[id]={done:done,t:setTimeout(function(){delete pend[id];fail({none:true});},60000)};
parent.postMessage({id:id,method:'GET',path:path},'*');});}
function loadShow(item){if(item.p)return item.p;
item.p=bridge('/api/v1/titles/'+encodeURIComponent(item.id)+'/episodes?files=1').then(function(r){
if(r.status!==200)throw {status:r.status};
var by={};Fidelity.episodeRows((r.body&&r.body.episodes)||[],{year:item.year||0,runtime:item.rt||0}).forEach(function(x){x.to=item.id;(by[x.season]=by[x.season]||[]).push(x);});
item.eps=by;}).catch(function(err){item.p=null;throw err;});
return item.p;}
function failure(err){return err&&err.status===403?'Can’t load the episodes: HolyArrs refused the request (the plugin needs the library.read permission, and you the right to see the library).':
err&&err.status?'Can’t load the episodes: HolyArrs answered '+err.status+'.':'Can’t load the episodes: HolyArrs did not answer.';}

// A movie or an episode opens its page in the library: a message to the parent window, which HolyArrs honours right
// after a click, for a plugin page it knows. An episode has no page of its own, so it opens its show.
var toastTimer;
function toast(text){var n=document.getElementById('toast');n.textContent=text;n.hidden=false;clearTimeout(toastTimer);toastTimer=setTimeout(function(){n.hidden=true;},5000);}
function openTitle(id){if(parent===window||!id)return;var i=++seq;
pend[i]={done:function(d){if(d.status!==200)toast('HolyArrs would not open that page.');},
t:setTimeout(function(){delete pend[i];toast('This HolyArrs can’t open a library page from a plugin page. Update HolyArrs to use the links.');},2500)};
parent.postMessage({id:i,open:'/library/'+id},'*');}

// Rows. r is {film, year, note, ep, res, video, audio, chans, mbps, gb, limit:{head, short, detail}}.
function cell(col,r,x){
switch(col){
case 'film':var c=td('film'),ft=document.createElement('div'),name=document.createElement('span');ft.className='ft';
if(x){var b=document.createElement('button');b.type='button';b.className='tg';b.setAttribute('aria-expanded',x.open?'true':'false');b.setAttribute('aria-label','Show '+x.kids);
b.innerHTML='<svg viewBox="0 0 24 24"><path d="m9 6 6 6-6 6"/></svg>';ft.appendChild(b);}
if(r.to){name=document.createElement('button');name.type='button';name.className='t lk';}else name.className='t';
name.textContent=name.title=r.film;ft.appendChild(name);
if(r.year){var y=document.createElement('span');y.className='y';y.textContent=r.year;ft.appendChild(y);}
c.appendChild(ft);return c;
case 'note':var s=document.createElement('span'),n=td('n');s.className='score '+(r.note<5?'low':r.note<7?'mid':'hi');s.textContent=Math.round(r.note*10);n.appendChild(s);return n;
case 'ep':return td('n',r.ep>0?r.ep:'');
case 'res':return td('n',resLabel(r.res));
case 'video':return td('hide-phone',codec(r.video));
case 'audio':return td('hide-phone',codec(r.audio)+' '+r.chans);
case 'mbps':return td('n hide-phone',r.mbps.toFixed(1));
case 'gb':return td('n',r.gb.toFixed(1)+' GB');
default:var w=td('why hide-phone'),bb=document.createElement('b');bb.textContent=r.limit.short.charAt(0).toUpperCase()+r.limit.short.slice(1);
w.title=r.limit.head+'. '+r.limit.detail;w.appendChild(bb);w.appendChild(document.createTextNode(r.limit.detail));return w;}}
function rowEl(kind,r,lvl,x){var tr=document.createElement('tr');tr.className='lv'+lvl;
COLS[kind].forEach(function(c){tr.appendChild(cell(c,r,x));});if(x)tr.setAttribute('data-x','');if(r.to)tr.setAttribute('data-to',r.to);return tr;}
function say(kind,text){var tr=document.createElement('tr'),c=td('',text);tr.className='lv2 msg';c.colSpan=COLS[kind].length;tr.appendChild(c);return tr;}
// A group is one <tbody>: a movie, or a show with the seasons it has open and their episodes.
function groupEl(item){var g=document.createElement('tbody'),kind=item.k;g._item=item;
g.appendChild(rowEl(kind,item.r,0,item.seasons?{open:item.open,kids:'seasons'}:null));
if(item.open)item.seasons.forEach(function(s,i){var sr=rowEl(kind,s.r,1,{open:s.open,kids:'episodes'});sr.dataset.si=i;g.appendChild(sr);
if(!s.open)return;
if(s.state==='loading')g.appendChild(say(kind,'Loading episodes…'));
else if(s.state==='error')g.appendChild(say(kind,s.err));
else((item.eps&&item.eps[s.n])||[]).forEach(function(e){g.appendChild(rowEl(kind,e,2,null));});});
item.el=g;return g;}
function redraw(item){var old=item.el;if(!old||!old.isConnected)return;var had=old.contains(document.activeElement),ne=groupEl(item);old.replaceWith(ne);
if(had){var b=ne.querySelector('.tg');if(b)b.focus();}}

function movieItem(m){var r=Fidelity.scoreFile({size:m[2],runtime:m[3],year:m[1],res:m[4],video:m[5],audio:m[6],chans:m[7],fps:m[9]||0,depth:m[10]||0});
r.film=m[0];r.year=m[1];r.ep=0;r.to=m[8]||0;
return {k:'movie',r:r,hay:[m[0],m[1],resLabel(r.res),codec(r.video),codec(r.audio)].join(' ').toLowerCase()};}
function showItem(o){var mk=function(x,year){return {film:x.n,year:year,note:x.nt,ep:x.ep,res:x.r,video:x.v,audio:x.a,chans:x.c,mbps:x.m,gb:x.g,limit:{short:x.w[0],head:x.w[1],detail:x.w[2]}};};
var seasons=(o.ss||[]).map(function(s){return {r:mk(s,0),n:s.s,open:false,state:''};});
return {k:'show',r:mk(o,o.y||0),id:o.id,year:o.y||0,rt:o.rt||0,open:false,seasons:seasons,
hay:[o.n,o.y,resLabel(o.r),codec(o.v),codec(o.a)].concat(seasons.map(function(s){return s.r.film;})).join(' ').toLowerCase()};}

function setup(kind){
var card=document.querySelector('.card[data-kind="'+kind+'"]'),fl=document.querySelector('.fl[data-kind="'+kind+'"]'),
t=card.querySelector('table'),ths=t.tHead.rows[0].cells,sent=card.querySelector('[data-sentinel]'),empty=card.querySelector('[data-empty]'),
r=fl.querySelector('[data-f=r]'),v=fl.querySelector('[data-f=v]'),a=fl.querySelector('[data-f=a]'),
st={items:(kind==='movie'?D.movies.map(movieItem):D.shows.map(showItem)),view:[],drawn:0,col:'note',asc:true};
function val(it,c){var x=it.r;return c==='film'?x.film:c==='video'?codec(x.video):c==='audio'?codec(x.audio):c==='why'?x.limit.short:x[c];}
function count(){var n=st.view.length;cnt.textContent=n.toLocaleString()+' '+nouns[kind][n===1?0:1];}
function more(){var f=document.createDocumentFragment(),end=Math.min(st.drawn+CHUNK,st.view.length);
for(var i=st.drawn;i<end;i++)f.appendChild(groupEl(st.view[i]));t.appendChild(f);st.drawn=end;}
function near(){return sent.getBoundingClientRect().top<window.innerHeight+800;}
function fill(){if(card.hidden)return;if(st.drawn===0&&st.view.length)more();while(st.drawn<st.view.length&&near())more();}
function refresh(top){var s=q.value.toLowerCase(),res=r.value,vc=v.value,ac=a.value,c=st.col,num=NUM[c];
st.view=st.items.filter(function(it){return(!s||it.hay.indexOf(s)>-1)&&(!res||String(it.r.res)===res)&&(!vc||it.r.video===vc)&&(!ac||it.r.audio===ac);});
st.view.sort(function(x,z){var A=val(x,c),Z=val(z,c),d=num?A-Z:coll.compare(A,Z);return st.asc?d:-d;});
while(t.tBodies.length)t.removeChild(t.tBodies[0]);st.drawn=0;
empty.style.display=st.view.length?'none':'block';count();fill();if(top)window.scrollTo(0,0);}
r.onchange=v.onchange=a.onchange=function(){refresh(true);};
Array.prototype.forEach.call(ths,function(th){th.querySelector('button').onclick=function(){var c=th.dataset.col;
st.asc=st.col===c?!st.asc:(th.dataset.k==='s'||c==='note');st.col=c;
Array.prototype.forEach.call(ths,function(h){var ar=h.querySelector('.arrow');if(h===th){h.setAttribute('aria-sort',st.asc?'ascending':'descending');ar.textContent=st.asc?'↑':'↓';}else h.removeAttribute('aria-sort');});
refresh(true);};});
// A show opens into its seasons, a season into its episodes (read from HolyArrs the first time).
t.addEventListener('click',function(e){var go=e.target.closest('tr[data-to]');if(go&&t.contains(go)){openTitle(+go.dataset.to);return;}
var tr=e.target.closest('tr[data-x]');if(!tr||!t.contains(tr))return;
var item=tr.parentNode._item;
if(tr.dataset.si===undefined){item.open=!item.open;redraw(item);return;}
var s=item.seasons[+tr.dataset.si];s.open=!s.open;
if(s.open&&!item.eps){s.state='loading';redraw(item);
loadShow(item).then(function(){item.hay+=' '+Object.keys(item.eps).map(function(k){return item.eps[k].map(function(x){return x.film;}).join(' ');}).join(' ').toLowerCase();
item.seasons.forEach(function(x){if(x.state==='loading')x.state='';});redraw(item);},
function(err){item.seasons.forEach(function(x){if(x.state==='loading'){x.state='error';x.err=failure(err);}});redraw(item);});}
else redraw(item);});
window.addEventListener('scroll',function(){if(cur===kind)fill();},{passive:true});
window.addEventListener('resize',function(){if(cur===kind)fill();});
kinds[kind]={card:card,fl:fl,refresh:refresh,fill:fill,count:count,st:st};}
setup('movie');setup('show');kinds.movie.refresh();
q.oninput=function(){kinds[cur].refresh(true);};
Array.prototype.forEach.call(seg.querySelectorAll('button'),function(btn){btn.onclick=function(){
cur=btn.dataset.k;
Array.prototype.forEach.call(seg.querySelectorAll('button'),function(x){x.setAttribute('aria-pressed',x===btn?'true':'false');});
for(var k in kinds){kinds[k].card.hidden=k!==cur;kinds[k].fl.hidden=k!==cur;}
kinds[cur].refresh(true);};});
Array.prototype.forEach.call(document.querySelectorAll('time.ts'),function(e){var d=new Date(e.getAttribute('datetime'));
if(!isNaN(d))e.textContent=d.toLocaleString(undefined,{dateStyle:'medium',timeStyle:'short'});});
var dlg=document.getElementById('how');
document.getElementById('open').onclick=function(){dlg.showModal();};
// Refresh: the page can only reach the plugin by loading a file of it. It loads rescan-<time>.js, which makes the
// plugin scan again now, whatever the age of the last scan, and then loads itself again. The address the page
// was loaded from lasts about ten minutes: past that, nothing can be loaded.
var loadedAt=Date.now(),again=document.getElementById('again');
again.onclick=function(){
if(Date.now()-loadedAt>9*60*1000){toast('This page has been open too long to refresh itself. Leave it and open it again to refresh the scores.');return;}
again.disabled=true;again.classList.add('spin');again.title='Refreshing…';
var s=document.createElement('script');s.src='rescan-'+Date.now()+'.js';
s.onload=s.onerror=function(){location.reload();};
document.head.appendChild(s);};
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

var pageTmpl = template.Must(template.New("page").Parse(pageHTML))

// pageRow is a row as the filters need it.
type pageRow struct {
	Row
	ResLabel string
}

// kindPage is what the server draws of one table: the filters, built from what the library really has.
// The rows themselves are drawn by the page, from the data it carries.
type kindPage struct {
	Kind, Title, Noun string
	Hidden            bool
	Count             int
	Res, Video, Audio []opt
}

func newKindPage(kind, title, noun string, hidden bool, src []Row) kindPage {
	rows := make([]pageRow, 0, len(src))
	for _, r := range src {
		rows = append(rows, pageRow{Row: r, ResLabel: resLabel(r.Res)})
	}
	k := kindPage{Kind: kind, Title: title, Noun: noun, Hidden: hidden, Count: len(rows)}
	k.Res, k.Video, k.Audio = options(rows)
	return k
}

// pageShow is a show, or one of its seasons, as the page carries it: already scored, with short keys.
// The episodes are not in it: the page reads them when a season opens.
type pageShow struct {
	N  string     `json:"n"`
	Y  int        `json:"y,omitempty"`
	ID int        `json:"id,omitempty"`
	RT int        `json:"rt,omitempty"` // minutes an episode runs when the episode does not say
	S  *int       `json:"s,omitempty"`  // the season's number, for a season
	Nt float64    `json:"nt"`           // the note out of 10
	Ep int        `json:"ep"`           // episodes with a file
	R  int        `json:"r"`            // resolution
	V  string     `json:"v"`            // video codec
	A  string     `json:"a"`            // audio codec
	C  string     `json:"c"`            // channels
	M  float64    `json:"m"`            // Mbit/s
	G  float64    `json:"g"`            // GB
	W  [3]string  `json:"w"`            // what holds it back: short, head, detail
	Ss []pageShow `json:"ss,omitempty"` // the seasons
}

func newPageShow(r Row) pageShow {
	p := pageShow{N: displayName(r), Y: r.Year, ID: r.ID, RT: r.Runtime, Nt: r.Note, Ep: r.Episodes, R: r.Res, V: r.Video, A: r.Audio, C: r.Chans,
		M: r.Mbps, G: r.GB, W: [3]string{r.Limit.Short, r.Limit.Head, r.Limit.Detail}}
	for _, s := range r.Children {
		sp := newPageShow(s)
		n := s.Season
		sp.S = &n
		p.Ss = append(p.Ss, sp)
	}
	return p
}

// displayName is a title without the year the library name ends with: the page shows the year apart.
func displayName(r Row) string {
	if n := len(r.Film) - len(yearSuffix(r)); n > 0 && r.Film[n:] == yearSuffix(r) {
		return r.Film[:n]
	}
	return r.Film
}

// pageData is what the page carries to build its tables. A movie is one small record, [name, year,
// size, running time, resolution, video, audio, channels, title id, images a second, bits a colour], and the page scores it with score.js: that
// is what keeps a library of tens of thousands of movies inside the 20 MB HolyArrs reads of a plugin's
// answer. It is JSON that is safe inside a script element (< > & are escaped).
func pageData(s *Snapshot) (template.JS, error) {
	movies := make([][]any, 0, len(s.Rows))
	for _, r := range sortedByNote(s.Rows) {
		movies = append(movies, []any{displayName(r), r.Year, r.Size, r.Secs, r.Res, r.Video, r.Audio, r.Chans, r.ID, r.FPS, r.Depth})
	}
	shows := make([]pageShow, 0, len(s.Shows))
	for _, r := range sortedByNote(s.Shows) {
		shows = append(shows, newPageShow(r))
	}
	b, err := json.Marshal(map[string]any{"movies": movies, "shows": shows})
	return template.JS(b), err
}

func sortedByNote(rows []Row) []Row {
	out := append([]Row(nil), rows...)
	sort.SliceStable(out, func(a, b int) bool { return out[a].Note < out[b].Note })
	return out
}

// RenderPage builds the page for a snapshot: the movies first, the TV shows behind the selector.
func RenderPage(s *Snapshot) ([]byte, error) { return RenderPageNext(s, time.Time{}) }

// RenderPageNext is RenderPage with the time of the next scan nobody asked for (zero when none is planned: then
// the next scan is the one a view of the page makes once the snapshot is older than pageAge).
func RenderPageNext(s *Snapshot, next time.Time) ([]byte, error) {
	auto := !next.IsZero()
	if !auto {
		next = s.At.Add(pageAge)
	}
	movies := newKindPage("movie", "Movie", "movie", false, s.Rows)
	shows := newKindPage("show", "Show", "show", true, s.Shows)
	data, err := pageData(s)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	err = pageTmpl.Execute(&buf, map[string]any{
		"At": s.At.Format("2006-01-02 15:04 UTC"), "AtISO": s.At.UTC().Format(time.RFC3339),
		"Next": next.UTC().Format("2006-01-02 15:04 UTC"), "NextISO": next.UTC().Format(time.RFC3339), "AutoNext": auto,
		"Movies": movies, "Kinds": []kindPage{movies, shows}, "ScoreJS": template.JS(scoreJS), "Data": data,
	})
	return buf.Bytes(), err
}

func yearSuffix(r Row) string {
	if r.Year == 0 {
		return ""
	}
	return " (" + strconv.Itoa(r.Year) + ")"
}

func resLabel(res int) string {
	if res >= 2160 {
		return "4K"
	}
	return strconv.Itoa(res) + "p"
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
	res = count(func(r pageRow) (string, string) { return strconv.Itoa(r.Res), r.ResLabel })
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
	n, _ := strconv.Atoi(s)
	return n
}

func upperFirst(s string) string {
	if s == "" {
		return s
	}
	r := []rune(s)
	return strings.ToUpper(string(r[0])) + string(r[1:])
}

// loaderTmpl is the page a request gets while the library is being scanned: a loader that says how far the scan is
// and asks again, with the theme HolyArrs hands every page (the --ha-* variables, with a fallback for an older
// HolyArrs). The address the page was loaded from lasts about ten minutes, so it stops asking a little before that.
var loaderTmpl = template.Must(template.New("loader").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>Fidelity</title>
<style>
html,body{margin:0;height:100%}
body{display:grid;place-items:center;background:var(--ha-bg,#111);color:var(--ha-text,#eee);font:15px/1.5 var(--ha-font,system-ui,sans-serif)}
.box{text-align:center;padding:24px;max-width:380px;width:100%;box-sizing:border-box}
.sp{width:28px;height:28px;margin:0 auto 14px;border:3px solid var(--ha-line-strong,#444);border-top-color:var(--ha-accent,#8ab4ff);border-radius:50%;animation:r 1s linear infinite}
p{margin:0;color:var(--ha-text-muted,#aaa)}h1{font-size:17px;margin:0 0 6px;font-weight:600}
progress{width:100%;height:8px;margin:12px 0 4px;accent-color:var(--ha-accent,#8ab4ff)}
.s{margin-top:4px;font-size:13px}
@keyframes r{to{transform:rotate(360deg)}}
@media(prefers-reduced-motion:reduce){.sp{animation:none}}
:root[data-ha-mode=dark]{color-scheme:dark}
</style></head><body><div class="box"><div class="sp" aria-hidden="true"></div>
<h1 id="t">Reading your library…</h1>
<p id="m">{{.Status}}</p>
{{if gt .Total 0}}<progress max="{{.Total}}" value="{{.Done}}" aria-label="Scan progress"></progress>{{end}}
{{if .Elapsed}}<p class="s">{{.Elapsed}}</p>{{end}}
</div>
<script>
var t0=Date.now();
setTimeout(function(){
if(Date.now()-t0>8*60*1000){document.getElementById('t').textContent='This is taking long';
document.getElementById('m').textContent='Leave this page and open it again in a moment.';document.querySelector('.sp').hidden=true;return;}
location.reload();},1500);
</script></body></html>`))

// loaderPage draws the loader for a scan that is at p and has run for elapsed (ok is false when no scan runs).
func loaderPage(p Progress, elapsed time.Duration, ok bool) []byte {
	d := struct {
		Status, Elapsed string
		Done, Total     int
	}{Status: "The scores appear as soon as the scan is done.", Done: p.Done, Total: p.Total}
	if ok {
		switch {
		case p.Phase == "details" && p.Total > 0:
			d.Status = fmt.Sprintf("Reading the files: %s of %s", thousands(p.Done), thousands(p.Total))
		case p.Done > 0:
			d.Status = fmt.Sprintf("%s titles read so far", thousands(p.Done))
		default:
			d.Status = "Asking HolyArrs for your titles. A big library takes a moment."
		}
		d.Elapsed = fmt.Sprintf("Running for %d s", int(elapsed.Seconds()))
	}
	var buf bytes.Buffer
	if err := loaderTmpl.Execute(&buf, d); err != nil {
		return []byte("Reading your library…")
	}
	return buf.Bytes()
}

// thousands writes n with a comma between the thousands: 12,400.
func thousands(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}
