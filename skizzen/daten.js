/* Invented sample data. Covers are drawn from a seed; their colours are content, not design. */
const rnd=s=>{let a=s*2654435761>>>0;return()=>{a=a+0x6D2B79F5|0;let t=Math.imul(a^a>>>15,1|a);t=t+Math.imul(t^t>>>7,61|t)^t;return((t^t>>>14)>>>0)/4294967296;};};
const PALS=[['#0f3b4c','#f2a541','#e4572e','#f7ecd0'],['#2b1b3d','#e0607e','#f9c784','#7fb7be'],['#e8dcc0','#1f4e5f','#d1495b','#edae49'],['#123524','#85a947','#efe3c2','#c84b31'],['#101c3b','#4f86c6','#e9edf2','#f25f5c'],['#5b1a18','#f1bb7b','#fd6467','#d8b70a'],['#d9e4dd','#39536b','#b8405e','#2eb086'],['#f4b942','#1c1c28','#97d8c4','#6b4e71'],['#1d1a31','#4d2d52','#9a4c95','#f08cae'],['#274029','#315c2b','#9ea93f','#f3f5e1'],['#c44536','#283d3b','#edddd4','#77a6b6'],['#3a506b','#5bc0be','#e7f0ee','#0b132b']];

// Seven ways to draw a cover: sun, ridges, stripes, rings, blocks, waves, tiles
const cover=seed=>{
  const r=rnd(seed+7),p=PALS[seed%PALS.length],n=k=>r()*k,f=x=>x.toFixed(1);let g='';
  const kind=(seed*5+(seed>>3))%7;
  if(kind===0){g=`<circle cx="${f(30+n(40))}" cy="${f(30+n(22))}" r="${f(14+n(14))}" fill="${p[1]}"/>`;for(let i=0;i<5;i++)g+=`<rect y="${62+i*8}" width="100" height="${f(1.5+i*1.2)}" fill="${p[2+i%2]}"/>`;}
  if(kind===1){for(let i=0;i<4;i++){let d=`M0 100V${f(42+i*13)}`;for(let x=0;x<=100;x+=12.5)d+=`L${x} ${f(34+i*14+n(20))}`;g+=`<path d="${d}V100Z" fill="${p[(i+1)%4]}" opacity="${f(.65+i*.1)}"/>`;}}
  if(kind===2){let x=0;while(x<100){const w=3+n(13);g+=`<rect x="${f(x)}" width="${f(w)}" height="100" fill="${p[Math.floor(n(4))]}"/>`;x+=w;}g+=`<rect x="14" y="${f(20+n(40))}" width="72" height="14" fill="${p[0]}"/>`;}
  if(kind===3){const x=f(25+n(50)),y=f(25+n(50));for(let i=8;i>0;i--)g+=`<circle cx="${x}" cy="${y}" r="${i*9}" fill="${p[i%4]}"/>`;}
  if(kind===4){for(let i=0;i<9;i++)g+=`<rect x="${f(n(80))}" y="${f(n(80))}" width="${f(10+n(42))}" height="${f(6+n(34))}" fill="${p[1+i%3]}" opacity=".88"/>`;}
  if(kind===5){for(let i=0;i<8;i++){const y=12+i*12,a=f(4+n(9));g+=`<path d="M-5 ${y}q13-${a} 27 0t27 0 27 0 27 0" fill="none" stroke="${p[1+i%3]}" stroke-width="${f(3+n(4))}"/>`;}}
  if(kind===6){for(let i=0;i<16;i++){const x=i%4*25,y=(i>>2)*25,c=p[Math.floor(n(4))];g+=r()>.5?`<path d="M${x} ${y}h25a25 25 0 0 1-25 25Z" fill="${c}"/>`:`<path d="M${x+25} ${y+25}v-25l-25 25Z" fill="${c}"/>`;}}
  return `<span class="art"><svg viewBox="0 0 100 100" preserveAspectRatio="xMidYMid slice" aria-hidden="true"><rect width="100" height="100" fill="${p[0]}"/>${g}</svg></span>`;};

const ARTISTS=['Mira Solberg','Ostwind Quartett','Anouk Brandt','Kupferdraht','Tomoe Arakida','Die Nachtzüge','Halina Voss','Orrin Pale','Kollektiv Lot','Saltmarsh Radio','Juno Takahara','Pixelgarten'];
const W1=['Glas','Nacht','Nord','Salz','Hafen','Kupfer','Stern','Regen','Winter','Feld','Licht','Stein','Wolken','Morgen','Moos','Funken'];
const W2=['meer','bus','licht','wege','garten','karte','zeit','stadt','tal','klang','haus','bogen','post','spiel','ufer','fahrt'];
const DEC=[[1960,14],[1970,27],[1980,47],[1990,72],[2000,128],[2010,108],[2020,86]];
const ALBUMS=[];
DEC.forEach(([d,n])=>{for(let i=0;i<n;i++){const id=ALBUMS.length,r=rnd(id+101),q=r(),l=r(),g=r();
  ALBUMS.push({id,t:W1[Math.floor(r()*16)]+W2[Math.floor(r()*16)],a:ARTISTS[Math.floor(r()*12)],y:d+Math.floor(r()*(d===2020?7:10)),
    n:4+Math.floor(r()*16),fmt:q<.06?'FLAC 24':q<.72?'FLAC 16':'MP3',ly:l<.3?'Mitlaufend':l<.46?'Text':l<.64?'Instrumental':'Fehlen',
    kind:g<.2?'Soundtrack':g<.86?'Album':g<.94?'EP':'Single',gap:r()<.05,h:72+Math.floor(r()*28)});}});
ALBUMS.forEach(a=>a.c=PALS[a.id%PALS.length][(a.id*3+1)%4]);
const FEAT=ALBUMS.length-30;                              // the album the sketch opens in detail
Object.assign(ALBUMS[FEAT],{t:'Nordlys',a:'Mira Solberg',y:2025,n:8,fmt:'FLAC 24',ly:'Mitlaufend',kind:'Album',gap:false});
const TRACKS=[['Polar','3:20','Mitlaufend'],['Drift','4:01','Mitlaufend'],['Funken','3:48','Text'],['Unter Eis','5:36','Mitlaufend'],['Zwischenhalt','1:12','Instrumental'],['Leuchtfeuer','4:27','Mitlaufend'],['Tauwetter','3:55','Fehlen'],['Nordlys','6:44','Mitlaufend']];
const LINES=[['0:12','Der Schnee hält still, die Straße auch'],['0:18','Ein Fenster wirft sein Gelb ins Blau'],['0:25','Ich zähl die Masten bis zum Meer'],['0:31','Und keiner davon weiß genau'],['0:39','Wie weit es ist'],['0:44','Wie weit es war'],['0:52','Polar, polar'],['0:58','Die Nacht bleibt klar']];

const LANES=[
 {id:'auto',l:'auto',mode:'Importiert von selbst, wenn der Treffer sicher ist',items:[
  {s:301,t:'Glasmeer',a:'Anouk Brandt',n:4,st:'bitte wählen',pill:'locked',score:8,why:['1 Titel heißt anders','Jahr: 2024 statt 2025','Längen stimmen'],tr:[['1','Ebbe','3:41'],['2','Glasmeer','5:02'],['3','<del>Salz (Master2)</del> <ins>Salz</ins>','4:17'],['4','Unter Grund','6:30']],go:'Importieren'},
  {s:318,t:'Vier Wände',a:'Ostwind Quartett',n:3,st:'schon vorhanden',pill:'locked',score:10,why:['In der Bibliothek als MP3 320','Hier als FLAC 16','Gleiche Titelzahl'],tr:[['1','Tür','2:58'],['2','Fenster','4:44'],['3','Boden','3:33']],go:'Vorhandenes ersetzen'}]},
 {id:'preview',l:'preview',mode:'Zeigt nur, was geschehen würde',items:[
  {s:333,t:'Nachtbus',a:'Kupferdraht',n:2,st:'sicher',pill:'applied',score:10,why:['Titel, Längen und Barcode stimmen'],tr:[['1','Nachtbus','3:52'],['2','Nachtbus (Instrumental)','3:52']],go:'Jetzt importieren'}]},
 {id:'prepare',l:'prepare',mode:'Warteplatz: MusicBrainz kennt diese Alben noch nicht',items:[
  {s:347,t:'Lanterns of Orrin',a:'Tomoe Arakida',n:14,st:'sucht 27.12.',wait:1},
  {s:352,t:'Harbor Town (Lo-Fi Edit)',a:'Saltmarsh Radio',n:1,st:'sucht 22.12.',wait:1}]},
 {id:'bootleg',l:'bootleg',mode:'Wird so eingelagert, wie es ist; die Tags bleiben deine',items:[
  {s:366,t:'Pixelgarten Gamerip',a:'Pixelgarten',n:38,st:'bereit',raw:1}]}];
const FIELDS=[['Titel','Lanterns of Orrin OST','Lanterns of Orrin (Original Score)',1],['Künstler','Various','Tomoe Arakida',1],['Datum','2023','2023-04-12',1],['Katalognummer','–','LNTN-0042',1],['Titelliste','14 Titel, englisch','14 Titel, japanisch und Umschrift',1],['Längen','aus FLAC, genau','auf Sekunden gerundet',0]];
const NEWS=[['18','Dez','Mira Solberg','Fjordpost','Single · Tidal, noch nicht in MusicBrainz',401],['11','Dez','Kupferdraht','Nachtbus','Single · MusicBrainz',333],['04','Dez','Anouk Brandt','Ebbe live','Live · MusicBrainz',415]];
const SOON=[['16','Jan','Halina Voss','Steinzeit','Album · angekündigt',422],['06','Feb','Orrin Pale','Feldpost','EP · angekündigt',431]];
const FINDS=[[String(ALBUMS.filter(a=>a.gap).length),'Alben unvollständig','Titel fehlen gegenüber MusicBrainz.','Fehlende holen'],['12','Alben ohne Cover','Für 9 davon hat das Cover Art Archive ein Bild.','Cover ansehen'],['26','Alben ohne Jahr','Meist eingelagert ohne MusicBrainz.','Jahr ergänzen'],['7','Mögliche Dubletten','Gleiches Album in zwei Fassungen.','Vergleichen'],['19','Künstler doppelt geschrieben','Etwa „Tomoe Arakida“ und „Arakida Tomoe“.','Zusammenführen'],['3','Dateien beschädigt','Beim Prüfen abgebrochen.','Ersatz suchen'],['58','Fremde Dateien','Reste wie .url und .nfo in Albumordnern.','Durchsehen'],['34','Alben neu in MusicBrainz','Angaben dort wurden seit dem Import ergänzt.','Änderungen ansehen']];
