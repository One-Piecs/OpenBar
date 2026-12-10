// Run against the actual pinned public trend-workbench checkout; no vendored engine.
import {pathToFileURL} from 'node:url';
import {resolve} from 'node:path';
import {writeFileSync} from 'node:fs';
const {analyze}=await import(pathToFileURL(resolve(process.argv[2],'work/chan-market/lib/chan.ts')).href);
const {buildStrokeCenters}=await import(pathToFileURL(resolve(process.argv[2],'work/chan-market/lib/center-layers.ts')).href);
const sets=[];
let seed=42,price=3000;
const next=()=>{seed=(Math.imul(seed,1664525)+1013904223)>>>0;return seed>>>8};
const random=Array.from({length:2400},(_,i)=>{const open=price;price+=next()%31-15;return {time:1700000000000+i*3600000,open,close:price,high:Math.max(open,price)+next()%7,low:Math.min(open,price)-next()%7,volume:100,closed:true}});
const waves=Array.from({length:1000},(_,i)=>{const c=100+i*.015+Math.sin(i/7)*9+Math.sin(i/29)*14;return {time:1700000000000+i*3600000,open:c,close:c,high:c+1,low:c-1,volume:1000,closed:true}});
for(const [name,bars,cuts] of [['random',random,[60,120,400,800,1600,2400]],['waves',waves,[80,220,400,1000]]]){
 for(const end of cuts)for(const mode of ['new','old']){
  const input=bars.slice(0,end),a=analyze(input,{penMode:mode,skipTradePlans:true,skipCalibration:true});
  const point=p=>[p.index,p.price];
  const legs=xs=>xs.map(l=>({from:point(l.from),to:point(l.to),known:l.confirmedAt,confirmed:l.confirmed}));
  const centers=xs=>xs.map(z=>({first:z.startIndex,last:z.endIndex,low:z.low,high:z.high,broken:z.status==='broken'}));
  sets.push({name:name+'-'+end+'-'+mode,old:mode==='old',bars:input.map(b=>({T:b.time,O:b.open,H:b.high,L:b.low,C:b.close,V:b.volume})),pivots:a.fractals.map(f=>({point:point(f),known:f.confirmedAt,top:f.type==='top'})),pens:legs(a.strokes),segments:legs(a.segments),zones:centers(a.centers),penZones:centers(buildStrokeCenters(a.strokes))});
 }
}
writeFileSync(process.argv[3],JSON.stringify(sets));
console.log('Generated '+sets.length+' actual reference prefixes');
