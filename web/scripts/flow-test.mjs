import assert from "node:assert/strict";
import {build} from "esbuild";
const {outputFiles}=await build({entryPoints:["app/research/discovery/simulation.ts"],bundle:true,write:false,format:"esm"});
const {validate,compare,simulate,visits,baseline}=await import("data:text/javascript;base64,"+Buffer.from(outputFiles[0].contents).toString("base64"));
for(const pools of [[0,5],[1],[-1,6],[2.5,2.5],["5"],[],null]) assert.throws(()=>validate({pools}));
assert.throws(()=>validate({pools:[5],capacity:6}));
assert.equal(compare(baseline).passes,false);
const shared={pools:[5]};
const jobs=Array.from({length:5},()=>({at:0,level:3,duration:10}));
const run=simulate(shared,[...jobs,{at:1,level:5,duration:2},{at:2,level:1,duration:1}].map((j,i)=>i>0&&i<5?{...j,duration:20}:j));
assert.deepEqual(run.waits[1],[8]);
assert.deepEqual(run.waits[5],[10]);
assert.equal(run.end,20);
for (const scenario of [0,1,2]){
  const input=visits(1,scenario);
  assert.equal(input.length,840);
  assert.deepEqual(input,visits(1,scenario));
  assert.equal(simulate(shared,input).waits[0].length,840);
}
function* partitions(n) {
  if (!n) yield [];
  for(let i=1;i<=n;i++) for(const rest of partitions(n-i)) yield [i,...rest];
}
for(const seed of [1,101]){
  const results=[...partitions(5)].map(pools=>compare({pools},seed));
  assert.equal(results.length,16);
  console.log(seed,"passing",results.filter(r=>r.passes).map(r=>r.policy.pools));
  console.log("shared",results.at(-1).cases.map(c=>[c.rows[0].before.p95,c.rows[0].after.p95,c.worse]));
}
