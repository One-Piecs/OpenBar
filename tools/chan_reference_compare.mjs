// Run against the actual pinned public trend-workbench checkout; no vendored engine.
import {pathToFileURL} from 'node:url';
import {resolve} from 'node:path';
import {readFileSync,writeFileSync} from 'node:fs';
const {analyze}=await import(pathToFileURL(resolve(process.argv[2],'work/chan-market/lib/chan.ts')).href);
const {buildStrokeCenters}=await import(pathToFileURL(resolve(process.argv[2],'work/chan-market/lib/center-layers.ts')).href);
const sets=[];
let seed=42,price=3000;
const next=()=>{seed=(Math.imul(seed,1664525)+1013904223)>>>0;return seed>>>8};
const random=Array.from({length:2400},(_,i)=>{const open=price;price+=next()%31-15;return {time:1700000000000+i*3600000,open,close:price,high:Math.max(open,price)+next()%7,low:Math.min(open,price)-next()%7,volume:100,closed:true}});
const waves=Array.from({length:1000},(_,i)=>{const c=100+i*.015+Math.sin(i/7)*9+Math.sin(i/29)*14;return {time:1700000000000+i*3600000,open:c,close:c,high:c+1,low:c-1,volume:1000,closed:true}});
const direction=(score,threshold)=>score>=threshold?'long':score<=-threshold?'short':'neutral';
const options=mode=>({penMode:mode,skipTradePlans:true,skipCalibration:true});
function fixture(name,input,mode,kind,timeScale=1,analysis){
 const a=analysis??analyze(input,options(mode));
 const point=p=>[p.index,p.price];
 const legs=xs=>xs.map(l=>({from:point(l.from),to:point(l.to),known:l.confirmedAt,confirmed:l.confirmed}));
 const centers=xs=>xs.map(z=>({first:z.startIndex,last:z.endIndex,low:z.low,high:z.high,broken:z.status==='broken'}));
 const factors=a.bias.factors.map(f=>f.value);
 const score=factors.slice(0,3).reduce((sum,x)=>sum+x,0);
 return {name,kind,old:mode==='old',bars:input.map(b=>({T:b.time*timeScale,O:b.open,H:b.high,L:b.low,C:b.close,V:b.volume})),pivots:a.fractals.map(f=>({point:point(f),known:f.confirmedAt,top:f.type==='top'})),pens:legs(a.strokes),segments:legs(a.segments),zones:centers(a.centers),penZones:centers(buildStrokeCenters(a.strokes)),factors,biasLong:a.bias.long,structuralScore:score,referenceDirection:direction(score,7)};
}
for(const [name,bars,cuts] of [['random',random,[60,120,400,800,1600,2400]],['waves',waves,[80,220,400,1000]]]){
 for(const end of cuts)for(const mode of ['new','old']){
  sets.push(fixture(name+'-'+end+'-'+mode,bars.slice(0,end),mode,'baseline'));
 }
}
// Find concrete closed-input examples using the actual pinned reference,
// not merely all mathematical combinations of structural weights.
// The search is bounded; no assumption that either sign must be attainable.
const found=new Set(sets.filter(x=>x.structuralScore!==0&&Math.abs(x.structuralScore)<7).map(x=>Math.sign(x.structuralScore)));
for(const [name,bars] of [['random',random],['waves',waves]]){
 for(let end=60;end<=Math.min(bars.length,800)&&found.size<2;end+=7){
  for(const mode of ['new','old']){
   const input=bars.slice(0,end), a=analyze(input,options(mode));
   const score=a.bias.factors.slice(0,3).reduce((sum,f)=>sum+f.value,0);
   if(score!==0&&Math.abs(score)<7&&!found.has(Math.sign(score))){
    sets.push(fixture('witness-'+name+'-'+end+'-'+mode,input,mode,'witness',1,a));
    found.add(Math.sign(score));
   }
  }
 }
}
// Optional user-captured, already-confirmed exact input. No sort, repair,
// aggregation, or timestamp guessing. Reference Candle.time is seconds;
// native market.Bar.T is milliseconds. This is structural input parity,
// not a claim that either live feed admitted the same rows.
if(process.argv[4]){
 const data=JSON.parse(readFileSync(process.argv[4],'utf8'));
 if(!Array.isArray(data)||data.length<1||data.length>20)throw Error('Expected 1..20 captured inputs');
 const names=new Set();
 for(const item of data){
  if(typeof item.name!=='string'||!item.name||names.has(item.name)||!Array.isArray(item.bars)||item.bars.length<35||item.bars.length>5000||typeof item.old!=='boolean')throw Error('Invalid captured fixture');
  names.add(item.name);
  let last=0;
  const input=item.bars.map((b,i)=>{
   if(!Number.isSafeInteger(b.T)||b.T<=last||b.T%1000!==0||![b.O,b.H,b.L,b.C,b.V].every(Number.isFinite)||b.L<=0||b.V<0||b.H<Math.max(b.O,b.C,b.L)||b.L>Math.min(b.O,b.C))throw Error(item.name+': invalid row '+i);
   last=b.T;
   return {time:b.T/1000,open:b.O,high:b.H,low:b.L,close:b.C,volume:b.V,closed:true};
  });
  sets.push(fixture('captured-'+item.name,input,item.old?'old':'new','captured',1000));
 }
}
writeFileSync(process.argv[3],JSON.stringify(sets));
console.log('Generated '+sets.length+' actual reference prefixes; threshold witnesses: '+sets.filter(x=>x.structuralScore!==0&&Math.abs(x.structuralScore)<7).map(x=>x.name+'='+x.structuralScore).join(', '));
