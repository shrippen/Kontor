{
const $=(s,e=document)=>e.querySelector(s),$$=(s,e=document)=>[...e.querySelectorAll(s)];
const VIEWS=[['regal','Regal'],['bibliothek','Bibliothek'],['eingang','Eingang',6],['nachschub','Nachschub',3],['pflege','Pflege',8]];
const st={tint:'cover',fmt:'',ly:'',kind:'',dec:'',q:'',sort:'neu',list:false,sel:new Set(),tab:'titel',line:0,lane:'auto',item:0,care:'zustand',rule:0,shown:48};
const main=$('#view');
const btn=(t,say,c='btn-outline')=>`<button class="btn ${c}" data-say="${say}">${t}</button>`;
const small=(t,say,c='btn-outline')=>btn(t,say,c+' btn-sm');
const head=(t,s,r='')=>`<div class="page-head"><div><h1 class="page-title">${t}</h1><p class="sub">${s}</p></div>${r}</div>`;
const seg=(key,opts)=>`<div class="seg" role="group">${opts.map(([v,l])=>`<button data-set="${key}" data-v="${v}" aria-pressed="${String(st[key])===v}">${l}</button>`).join('')}</div>`;
const tabs=(key,opts)=>`<div class="tabs" role="tablist">${opts.map(([v,l,c])=>`<button role="tab" data-set="${key}" data-v="${v}" aria-selected="${st[key]===v}">${l}${c?` <span class="count">${c}</span>`:''}</button>`).join('')}</div>`;
const tile=(a,extra='')=>`<a class="cover" href="#album-${a.id}">${cover(a.id)}${extra}<b>${a.t}</b><small>${a.a} · ${a.y}</small></a>`;

// ── Regal: the collection as a shelf ──
const TINTS={cover:null,
 fmt:{'FLAC 24':'var(--cyan)','FLAC 16':'var(--aqua)','MP3':'var(--orange)'},
 ly:{'Mitlaufend':'var(--aqua)','Text':'var(--cyan)','Instrumental':'var(--fg3)','Fehlen':'var(--orange)'}};
const regal=()=>{
  const sums=DEC.map(([d])=>ALBUMS.filter(a=>a.y>=d&&a.y<d+10).reduce((s,a)=>s+a.n+6,0)),max=Math.max(...sums),map=TINTS[st.tint];
  const boards=DEC.map(([d])=>{const xs=ALBUMS.filter(a=>a.y>=d&&a.y<d+10).sort((x,y)=>x.y-y.y||x.id-y.id);
    return `<div class="board"><button data-dec="${d}" aria-label="Alben der ${d}er zeigen">${d}</button><div class="spines" aria-hidden="true">${xs.map((a,i)=>`<i data-a="${a.id}"${i===xs.length-1&&d!==2000?' class="lean"':''} style="--c:${map?map[a[st.tint]]:a.c};width:${((a.n+6)/max*97).toFixed(3)}%;height:${a.h}%"></i>`).join('')}</div><span class="num">${xs.length}</span></div>`;}).join('');
  const legend=map?Object.entries(map).map(([k,c])=>`<li><i style="--c:${c}"></i>${k}</li>`).join(''):'<li>Ein Rücken = ein Album</li><li>Breite = Titelzahl</li><li>Zahl rechts = Alben</li>';
  const pct=f=>Math.round(ALBUMS.filter(f).length/ALBUMS.length*100);
  const row=(l,p,c)=>`<span>${l}</span><div class="progress-bar" role="img" aria-label="${l}: ${p} %"><i data-tier="${c}" style="--p:${p}%"></i></div><span>${p} %</span>`;
  return head('Regal',`${ALBUMS.length} Alben, ${ALBUMS.reduce((s,a)=>s+a.n,0).toLocaleString('de')} Titel, geordnet nach Jahrzehnt.`)+
  `<section class="shelf" aria-label="Alben je Jahrzehnt"><div class="shelf-tools"><span class="sub">Färben nach</span>${seg('tint',[['cover','Cover'],['fmt','Qualität'],['ly','Lyrics']])}</div>${boards}<ul class="legend">${legend}</ul></section>
  <div class="cols"><section><h2 class="h-label">Braucht dich</h2><ul class="filter-list">
    <li><a href="#eingang">Alben im Eingang wählen<small>2</small></a></li><li><a href="#eingang" data-lane="prepare">Bei MusicBrainz eintragen<small>2</small></a></li><li><a href="#nachschub">Neue Releases<small>3</small></a></li><li><a href="#pflege">Unvollständige Alben<small>${FINDS[0][0]}</small></a></li></ul></section>
  <section><h2 class="h-label">Zustand der Sammlung</h2><div class="detail-rows">${row('Verlustfrei',pct(a=>a.fmt!=='MP3'),'green')}${row('Lyrics oder instrumental',pct(a=>a.ly!=='Fehlen'),'yellow')}${row('Vollständig',pct(a=>!a.gap),'green')}</div></section>
  <section><h2 class="h-label">Zuletzt eingelagert</h2><div class="strip-covers">${[FEAT,FEAT+3,FEAT+7,FEAT+12].map(i=>`<a class="cover" href="#album-${i}" aria-label="${ALBUMS[i].t}, ${ALBUMS[i].a}">${cover(i)}</a>`).join('')}</div></section></div>`;};

// ── Bibliothek: cover wall with facets and bulk editing ──
const hits=()=>{const q=st.q.toLowerCase();return ALBUMS.filter(a=>(!st.fmt||a.fmt===st.fmt)&&(!st.ly||a.ly===st.ly)&&(!st.kind||a.kind===st.kind)&&(!st.dec||Math.floor(a.y/10)*10===+st.dec)&&(!q||(a.t+' '+a.a).toLowerCase().includes(q)))
  .sort(st.sort==='neu'?(a,b)=>b.id-a.id:st.sort==='jahr'?(a,b)=>a.y-b.y:(a,b)=>a.a.localeCompare(b.a)||a.y-b.y);};
const facet=(key,l,vals)=>`<div><h2 class="h-label">${l}</h2><ul class="filter-list">${vals.map(v=>`<li><button data-facet="${key}" data-v="${v}" aria-pressed="${String(st[key])===String(v)}">${v}<small>${ALBUMS.filter(a=>key==='dec'?Math.floor(a.y/10)*10===v:a[key]===v).length}</small></button></li>`).join('')}</ul></div>`;
const results=()=>{const xs=hits(),page=xs.slice(0,st.shown);
  const pick=a=>`<label class="check" title="Auswählen"><input type="checkbox" data-sel="${a.id}" aria-label="${a.t} auswählen"${st.sel.has(a.id)?' checked':''}><span class="check-box"><svg viewBox="0 0 24 24"><path d="M5 12l5 5 9-10"/></svg></span></label>`;
  const body=!xs.length?'<p>Kein Album passt zu dieser Auswahl.</p>':st.list
   ?`<div class="table-wrap"><table class="table"><thead><tr><th></th><th>Album</th><th>Künstler</th><th class="num">Jahr</th><th class="num">Titel</th><th>Qualität</th><th>Lyrics</th></tr></thead><tbody>${page.map(a=>`<tr><td>${pick(a)}</td><td><a href="#album-${a.id}">${a.t}</a></td><td>${a.a}</td><td class="num">${a.y}</td><td class="num">${a.n}</td><td>${a.fmt}</td><td>${a.ly}</td></tr>`).join('')}</tbody></table></div>`
   :`<div class="wall-grid">${page.map(a=>`<div class="cell">${pick(a)}${tile(a,a.gap?'<em>unvollständig</em>':'')}</div>`).join('')}</div>`;
  return `<p class="sub">${xs.length} Alben</p>${body}${xs.length>st.shown?'<button class="btn btn-outline" data-more>Mehr zeigen</button>':''}`+
   (st.sel.size?`<div class="bulk-bar"><span class="n">${st.sel.size}<small>gewählt</small></span>${small('Tags ändern','Öffnet die gemeinsamen Felder; vor dem Schreiben siehst du jede Änderung')}${small('Lyrics suchen','Sucht bei LRCLIB, Treffer erscheinen zur Durchsicht')}${small('Neu abgleichen','Vergleicht mit MusicBrainz')}${small('Nach Regel ablegen','Zeigt zuerst alle Umbenennungen')}<button class="btn btn-quiet btn-sm" data-clear>Auswahl aufheben</button></div>`:'');};
const bibliothek=()=>head('Bibliothek','Alles, was eingelagert ist.',seg('list',[['false','Cover'],['true','Liste']]))+
  `<div class="filter-layout"><details class="filter-fold"${innerWidth>860?" open":""}><summary class="btn btn-outline btn-sm">Filter</summary><aside class="facets">${facet('kind','Art',['Album','EP','Single','Soundtrack'])}${facet('fmt','Qualität',['FLAC 24','FLAC 16','MP3'])}${facet('ly','Lyrics',['Mitlaufend','Text','Instrumental','Fehlen'])}${facet('dec','Jahrzehnt',DEC.map(d=>d[0]).reverse())}</aside></details>
  <div class="stack"><div class="btn-row"><label class="search"><span class="sr-only">Suchen</span><input class="input" id="q" type="search" placeholder="Album oder Künstler" value="${st.q.replace(/"/g,'&quot;')}"></label><label><span class="sr-only">Sortieren</span><select class="select" id="sort"><option value="neu">Neu eingelagert</option><option value="jahr">Jahr</option><option value="name">Künstler</option></select></label></div><div class="stack" id="results">${results()}</div></div></div>`;

// ── Album ──
const pathOf=(a,r=0)=>r===1?['Musik',a.a,`${a.t} (${a.y})`]:r===2?['Musik',`${Math.floor(a.y/10)*10}er`,`${a.a} – ${a.t}`]:a.kind==='Soundtrack'?['Musik','Soundtracks',`[${a.y}] ${a.t}`]:['Musik',a.a,`[${a.y}] ${a.t}`];
const trackList=a=>a.id===FEAT?TRACKS:Array.from({length:a.n},(_,i)=>{const r=rnd(a.id*31+i);return[W1[Math.floor(r()*16)]+W2[Math.floor(r()*16)],`${2+Math.floor(r()*4)}:${String(Math.floor(r()*60)).padStart(2,'0')}`,a.ly];});
const album=a=>{const ext=a.fmt==='MP3'?'mp3':'flac',tr=trackList(a),p=pathOf(a);
  const T={
   titel:()=>`<div class="table-wrap"><table class="table"><thead><tr><th class="num">Nr.</th><th>Titel</th><th>Lyrics</th><th class="num">Länge</th></tr></thead><tbody>${tr.map((t,i)=>`<tr><td class="num">${i+1}</td><td>${t[0]}</td><td>${t[2]}</td><td class="num">${t[1]}</td></tr>`).join('')}</tbody></table></div>`,
   lyrics:()=>`<div class="cols" style="margin-top:0"><div><h2 class="h-label">1 · ${tr[0][0]}</h2><div class="lyrics">${LINES.map((l,i)=>`<button data-line="${i}" aria-current="${i===st.line}"><span class="num">${l[0]}</span><span>${l[1]}</span></button>`).join('')}</div></div>
     <div class="stack"><h2 class="h-label">Ausgewählte Zeile</h2><dl class="kv"><dt>Zeit</dt><dd class="num">${LINES[st.line][0]}</dd><dt>Text</dt><dd>${LINES[st.line][1]}</dd><dt>Quelle</dt><dd>LRCLIB</dd><dt>Gespeichert</dt><dd>In der Datei und als .lrc daneben</dd></dl><div class="btn-row">${small('Zeile ändern','Text und Zeit werden direkt in der Zeile bearbeitet')}${small('Alles verschieben','Verschiebt alle Zeiten um einen festen Wert')}${small('Andere Fassung suchen','Zeigt weitere Treffer zum Vergleich')}</div></div></div>`,
   tags:()=>`<div class="table-wrap"><table class="table"><thead><tr><th>Feld</th><th>In deinen Dateien</th><th>MusicBrainz</th></tr></thead><tbody>${[['Album',a.t,a.t],['Album-Künstler',a.a,a.a],['Jahr',a.y,a.y],['Genre','Elektronik','Elektronik, Ambient'],['Label','–','Lot Records'],['Art',a.kind,a.kind]].map(f=>`<tr><td>${f[0]}</td><td>${f[1]}</td><td>${f[1]===f[2]?'gleich':`<span class="diff"><ins>${f[2]}</ins></span>`}</td></tr>`).join('')}</tbody></table></div><div class="btn-row">${btn('2 Änderungen übernehmen','Schreibt Genre und Label in alle Dateien; im Verlauf umkehrbar','btn-accent')}${btn('Von Hand ändern','Macht die Felder bearbeitbar')}</div>`,
   dateien:()=>`<ul class="dirtree"><li><span class="dir">${p[0]}/</span><ul><li><span class="dir">${p[1]}/</span><ul><li><span class="dir">${p[2]}/</span><ul><li>cover.jpg</li>${tr.map((t,i)=>`<li>01.${String(i+1).padStart(2,'0')} - ${t[0]}.${ext}</li>`).join('')}</ul></li></ul></li></ul></li></ul><div class="btn-row">${small('Nach Regel ablegen','Der Ordner entspricht bereits der Regel')}${small('Dateien prüfen','Liest jede Datei vollständig und meldet Fehler')}</div>`,
   verlauf:()=>`<ul class="timeline">${[['18','Dez','Lyrics für 6 Titel ergänzt','LRCLIB'],['12','Dez','Cover ersetzt','Cover Art Archive, 1400 × 1400'],['12','Dez','Eingelagert aus auto','plugin, Treffer bei MusicBrainz sicher']].map(v=>`<li><span class="date-tile"><b>${v[0]}</b>${v[1]}</span><span>${v[2]}<br><small class="sub">${v[3]}</small></span>${small('Rückgängig','Stellt den Stand davor wieder her','btn-quiet')}</li>`).join('')}</ul>`};
  return `<header class="hero-album"><div class="glow" aria-hidden="true">${cover(a.id)}</div><div class="hero-in">${cover(a.id)}<div><h1>${a.t}</h1><p>${a.a}</p><p class="num">${a.y} · ${a.kind} · ${a.n} Titel · ${a.fmt}</p><div class="btn-row">${btn('Bearbeiten','Macht alle Felder dieser Seite bearbeitbar','btn-primary')}${btn('Cover wechseln','Zeigt Bilder aus dem Cover Art Archive und aus dem Ordner')}${btn('In Navidrome öffnen','Öffnet dieses Album in Navidrome')}</div></div></div></header>
  <div class="stack">${tabs('tab',[['titel','Titel'],['lyrics','Lyrics'],['tags','Tags'],['dateien','Dateien'],['verlauf','Verlauf']])}${T[st.tab]()}</div>
  <section style="margin-top:2.2rem"><h2 class="h-label">Mehr von ${a.a}</h2><div class="wall-grid">${ALBUMS.filter(x=>x.a===a.a&&x.id!==a.id).slice(-6).reverse().map(x=>tile(x)).join('')}</div></section>`;};

// ── Eingang: four folders, four ways of handling ──
const desk=x=>{
  if(x.wait)return `<div class="bench-top"><div><h3>${x.a} – ${x.t}</h3><p>${x.n} Titel, ${x.st}</p></div><span class="pill">wartet</span></div>
   <ol class="steps is-row"><li class="is-done">Quellen</li><li aria-current="step">Angaben wählen</li><li>Bei MusicBrainz absenden</li><li>Importieren</li></ol>
   <div class="table-wrap"><table class="table"><thead><tr><th>Feld</th><th>Dateien</th><th>VGMdb</th></tr></thead><tbody>${FIELDS.map((f,i)=>`<tr><td>${f[0]}</td>${[0,1].map(k=>`<td><label class="check"><input type="radio" name="f${i}" data-field="${i}" value="${k}"${f[3]===k?' checked':''}><span class="check-dia"></span>${f[k+1]}</label></td>`).join('')}</tr>`).join('')}</tbody></table></div>
   <div class="btn-row">${btn('MusicBrainz-Formular öffnen','Öffnet das ausgefüllte Formular. Absenden tust du dort, danach importiert Kontor von selbst.','btn-primary')}${btn('Quelle hinzufügen','Bandcamp-, Tidal- oder VGMdb-Adresse einfügen')}${btn('So einlagern','Behält deine Tags und gleicht später weiter ab','btn-quiet')}</div>`;
  if(x.raw)return `<div class="bench-top"><div><h3>${x.t}</h3><p>${x.n} Titel, keine Suche bei MusicBrainz</p></div><span class="pill" data-state="applied">bereit</span></div>
   <div class="versus"><figure>${cover(x.s)}<figcaption>cover.png aus dem Ordner</figcaption></figure><b>→</b><div class="stack"><dl class="kv"><dt>Künstler</dt><dd>${x.a}</dd><dt>Album</dt><dd>${x.t}</dd><dt>Jahr</dt><dd>2019, aus den Tags</dd><dt>Kennzeichen</dt><dd>ohne MusicBrainz</dd></dl></div></div>
   <div><h4 class="h-label">Kommt nach</h4><div class="path-blocks"><span>Musik</span><i>/</i><span>Pixelgarten</span><i>/</i><span>[2019] Pixelgarten Gamerip</span></div></div>
   <div class="btn-row">${btn('So einlagern','38 Titel werden unverändert einsortiert','btn-primary')}${btn('Tags ändern','Macht die Felder bearbeitbar')}${btn('Doch bei MusicBrainz suchen','Verschiebt das Album nach prepare','btn-quiet')}</div>`;
  return `<div class="bench-top"><div><h3>${x.a} – ${x.t}</h3><p>${x.n} Titel, FLAC 16</p></div><span class="pill" data-state="${x.pill}">${x.st}</span></div>
   <div class="versus"><figure>${cover(x.s)}<figcaption>Dein Ordner, 600 × 600</figcaption></figure><b>→</b><figure>${cover(x.s)}<figcaption>MusicBrainz: Digital 2024, 1400 × 1400</figcaption></figure></div>
   <div><h4 class="h-label">Übereinstimmung ${x.score} von 10</h4><div class="progress-segs" data-tier="${x.score>9?'green':''}" role="img" aria-label="${x.score} von 10">${Array.from({length:10},(_,i)=>`<i${i<x.score?' class="on"':''}></i>`).join('')}</div><p class="sub">${x.why.join(' · ')}</p></div>
   <div class="table-wrap"><table class="table diff"><thead><tr><th class="num">Nr.</th><th>Titel</th><th class="num">Länge</th></tr></thead><tbody>${x.tr.map(t=>`<tr><td class="num">${t[0]}</td><td>${t[1]}</td><td class="num">${t[2]}</td></tr>`).join('')}</tbody></table></div>
   <div class="btn-row">${btn(x.go,'Geschieht sofort und steht umkehrbar im Verlauf','btn-primary')}${btn('Anderer Treffer','Zeigt weitere Ausgaben oder nimmt eine MusicBrainz-Adresse')}${btn('Warten lassen','Verschiebt das Album nach prepare','btn-quiet')}</div>`;};
const eingang=()=>{const L=LANES.find(l=>l.id===st.lane);st.item=Math.min(st.item,L.items.length-1);
  return head('Eingang',L.mode+'.')+`<div class="stack">${tabs('lane',LANES.map(l=>[l.id,l.l,l.items.length]))}<div class="bench"><div class="bench-list">${L.items.map((x,i)=>`<button class="bench-entry entry" data-item="${i}" aria-current="${i===st.item}">${cover(x.s)}<b>${x.t}</b><span class="num">${x.n}</span><small>${x.a}</small><small>${x.st}</small></button>`).join('')}</div><div class="bench-desk">${desk(L.items[st.item])}</div></div></div>`;};

// ── Nachschub: watched artists and the download queue ──
const nachschub=()=>{const rel=(r,act)=>`<li><span class="date-tile"><b>${r[0]}</b>${r[1]}</span><span style="display:grid;grid-template-columns:3.4rem minmax(0,1fr);gap:.9rem;align-items:center">${cover(r[5])}<span>${r[2]} – ${r[3]}<br><small class="sub">${r[4]}</small></span></span>${act}</li>`;
  const disc=ALBUMS.filter(a=>a.a==='Mira Solberg').slice(-6);
  return head('Nachschub','3 neue Releases bei 12 beobachteten Künstlern.',small('Künstler vorschlagen','Vorschläge aus Bibliothek und Navidrome-Favoriten'))+
  `<div class="cols" style="margin-top:0"><section><h2 class="h-label">Neu erschienen</h2><ul class="timeline">${NEWS.map(r=>rel(r,small('Holen','Steht in der Warteschlange'))).join('')}</ul></section><section><h2 class="h-label">Angekündigt</h2><ul class="timeline">${SOON.map(r=>rel(r,small('Vormerken','Wird am Erscheinungstag geholt','btn-quiet'))).join('')}</ul></section></div>
  <section style="margin-top:2rem"><h2 class="h-label">Mira Solberg, vorhanden und fehlend</h2><div class="wall-grid">${disc.map((a,i)=>i%3===1?`<a class="cover is-missing" href="#nachschub" data-say="Wird gesucht und geholt">${cover(a.id+500)}<em>fehlt</em><b>${a.t} II</b><small>${a.y+1}</small></a>`:tile(a)).join('')}</div></section>
  <div class="cols"><section><h2 class="h-label">Lädt</h2><div class="progress"><div class="progress-head"><span>Die Nachtzüge – Winterfahrt</span><span>7 / 11</span></div><div class="progress-bar" role="progressbar" aria-label="Winterfahrt" aria-valuenow="7" aria-valuemin="0" aria-valuemax="11"><i style="--p:64%"></i></div></div><p class="sub">Über plugin als FLAC 24, danach Prüfung und Eingang.</p></section>
  <section><h2 class="h-label">Durchgefallen</h2><div class="callout callout-danger"><strong>Kollektiv Lot – Feldkarte</strong><br>plugin meldete Erfolg, aber Titel 4 und 9 fehlen. Nicht übernommen.</div>${small('Nächste Quelle versuchen','Fragt die nächste Quelle in der Reihenfolge')}</section></div>`;};

// ── Pflege: health, folder structure, lyrics ──
const RULES=[['Wie heute','Künstler / [Jahr] Album',0],['Jahr hinten','Künstler / Album (Jahr)',1284],['Nach Jahrzehnt','Jahrzehnt / Künstler – Album',1284]];
const CARE={
 zustand:()=>`<div class="finds">${FINDS.map(f=>`<div class="find"><b>${f[0]}</b><strong>${f[1]}</strong><p>${f[2]}</p><div>${small(f[3],'Öffnet die Liste; geändert wird erst nach deiner Wahl')}</div></div>`).join('')}</div>`,
 struktur:()=>{const xs=[ALBUMS[FEAT],ALBUMS.find(a=>a.kind==='Soundtrack'&&a.y>2000),ALBUMS.find(a=>a.y<1990&&a.kind==='Album')];
  return `<div class="cols" style="margin-top:0"><section class="stack"><h2 class="h-label">Regel für Alben</h2>${RULES.map((r,i)=>`<label class="check"><input type="radio" name="rule" value="${i}"${st.rule===i?' checked':''}><span class="check-dia"></span><span>${r[0]}<br><small class="sub">${r[1]}</small></span></label>`).join('')}
   <div class="path-blocks">${pathOf({a:'Künstler',t:'Album',y:'Jahr',kind:'Album'},st.rule).map(s=>s.replace('NaNer','Jahrzehnt')).map((s,i)=>`${i?'<i>/</i>':''}<span style="--c:var(${['--bg2','--aqua','--cyan'][i]})">${s}</span>`).join('')}<i>/</i><span style="--c:var(--orange)">Disc.Nr - Titel</span></div>
   <p class="sub">Eigene Regeln gelten zusätzlich für Soundtracks, Verschiedene Interpreten und Einlagerung ohne MusicBrainz.</p></section>
   <section class="stack"><h2 class="h-label">So sähe es aus</h2><ul class="dirtree">${xs.map(a=>{const p=pathOf(a,st.rule);return `<li><span class="dir">${p[1]}/</span><ul><li><span class="dir">${p[2]}/</span><ul><li>01.01 - ${trackList(a)[0][0]}.${a.fmt==='MP3'?'mp3':'flac'}</li></ul></li></ul></li>`;}).join('')}</ul></section></div>
   <div class="editbar"><span class="mode">${st.rule?`${ALBUMS.length} Ordner würden umziehen`:'Alle Ordner entsprechen der Regel'}</span>${st.rule?small('Plan ansehen','Listet jeden alten und neuen Pfad; erst danach lässt sich der Umzug starten'):''}</div>`;},
 lyrics:()=>{const m=TINTS.ly,c=k=>ALBUMS.filter(a=>a.ly===k).reduce((s,a)=>s+a.n,0),all=ALBUMS.reduce((s,a)=>s+a.n,0);
  return `<section class="stack"><h2 class="h-label">Alle ${all.toLocaleString('de')} Titel nach Lyrics</h2><div class="meter" role="img" aria-label="${Object.keys(m).map(k=>k+' '+c(k)).join(', ')}">${Object.entries(m).map(([k,v])=>`<i title="${k}: ${c(k)} Titel" style="--c:${v};--p:${c(k)/all*100}%"></i>`).join('')}</div><ul class="legend">${Object.entries(m).map(([k,v])=>`<li><i style="--c:${v}"></i>${k} ${c(k).toLocaleString('de')}</li>`).join('')}</ul></section>
  <section><h2 class="h-label">Gefunden, wartet auf dein Ja</h2><div class="table-wrap"><table class="table"><thead><tr><th>Titel</th><th>Album</th><th>Fassung</th><th></th></tr></thead><tbody>${[['Tauwetter','Nordlys','Mitlaufend, Länge passt'],['Hafenzeit','Salzufer','Nur Text'],['Moosklang','Regental','Mitlaufend, 4 s Abweichung']].map(r=>`<tr><td>${r[0]}</td><td>${r[1]}</td><td>${r[2]}</td><td><div class="btn-row">${small('Übernehmen','In die Datei geschrieben')}${small('Ansehen','Zeigt den Text mit Zeiten','btn-quiet')}</div></td></tr>`).join('')}</tbody></table></div><div class="btn-row">${btn('Alle fehlenden suchen','Läuft im Hintergrund, mit Rücksicht auf die Grenzen von LRCLIB','btn-accent')}${btn('Als instrumental markieren','Nimmt gewählte Titel aus der Suche')}</div></section>`;}};
const pflege=()=>head('Pflege','Lücken schließen, Ordnung halten. Vor jeder Änderung siehst du, was geschieht.')+`<div class="stack">${tabs('care',[['zustand','Zustand',8],['struktur','Ordnerstruktur'],['lyrics','Lyrics']])}${CARE[st.care]()}</div>`;

const PAGES={regal,bibliothek,eingang,nachschub,pflege};
const draw=()=>{const h=location.hash.slice(1),m=/^album-(\d+)$/.exec(h),a=m&&ALBUMS[+m[1]],v=a?'bibliothek':PAGES[h]?h:'regal';
  $$('[data-nav]').forEach(n=>n.innerHTML=VIEWS.map(([id,l,c])=>`<a href="#${id}"${id===v?' aria-current="page"':''}>${l}${c?` <span class="count">${c}</span>`:''}</a>`).join(''));
  $('#tip').hidden=true;main.innerHTML=a?album(a):PAGES[v]();if($('#sort'))$('#sort').value=st.sort;};
const say=t=>{const d=document.createElement('div');d.className='toast';d.textContent=t;$('#toasts').replaceChildren(d);setTimeout(()=>d.remove(),4500);};
// Redraw and put the focus back on the control that caused it
const redraw=sel=>{draw();$(sel)?.focus({preventScroll:true});};

document.addEventListener('click',e=>{
  const s=e.target.closest('.spines i');if(s){location.hash='album-'+s.dataset.a;return;}
  const b=e.target.closest('button,a');if(!b)return;const d=b.dataset;
  if(d.lane)st.lane=d.lane;
  if(d.set){st[d.set]=d.set==='list'?d.v==='true':d.v;if(d.set==='lane')st.item=0;redraw(`[data-set="${d.set}"][data-v="${d.v}"]`);}
  if(d.facet){st[d.facet]=String(st[d.facet])===d.v?'':d.v;st.shown=48;redraw(`[data-facet="${d.facet}"][data-v="${d.v}"]`);}
  if(d.dec){Object.assign(st,{dec:d.dec,fmt:'',ly:'',kind:'',q:''});location.hash='bibliothek';}
  if(d.item){st.item=+d.item;redraw(`[data-item="${d.item}"]`);}
  if(d.line){st.line=+d.line;redraw(`[data-line="${d.line}"]`);}
  if('more' in d){st.shown+=48;$('#results').innerHTML=results();}
  if('clear' in d){st.sel.clear();$('#results').innerHTML=results();}
  if(d.say){if(b.tagName==='A')e.preventDefault();say(d.say);}});
document.addEventListener('input',e=>{if(e.target.id==='q'){st.q=e.target.value;st.shown=48;$('#results').innerHTML=results();}});
document.addEventListener('change',e=>{const t=e.target;
  if(t.id==='sort'){st.sort=t.value;$('#results').innerHTML=results();}
  if(t.dataset.sel){const i=+t.dataset.sel;t.checked?st.sel.add(i):st.sel.delete(i);$('#results').innerHTML=results();$(`[data-sel="${i}"]`)?.focus({preventScroll:true});}
  if(t.dataset.field)FIELDS[t.dataset.field][3]=+t.value;
  if(t.name==='rule'){st.rule=+t.value;redraw(`[name=rule][value="${st.rule}"]`);}});
document.addEventListener('pointermove',e=>{const s=e.target.closest?.('.spines i'),tip=$('#tip');if(!s){tip.hidden=true;return;}
  const a=ALBUMS[s.dataset.a];if(tip.dataset.a!==s.dataset.a||tip.hidden){tip.dataset.a=s.dataset.a;tip.innerHTML=`${cover(a.id)}<span><b>${a.t}</b><br>${a.a}<br><small>${a.y} · ${a.n} Titel · ${a.fmt}</small></span>`;tip.hidden=false;}
  tip.style.left=Math.max(8,Math.min(e.clientX+14,innerWidth-tip.offsetWidth-8))+'px';tip.style.top=Math.max(8,e.clientY-tip.offsetHeight-16)+'px';});
addEventListener('hashchange',()=>{if(location.hash.startsWith('#album-')){st.tab='titel';st.line=0;}draw();scrollTo(0,0);});
draw();
}
