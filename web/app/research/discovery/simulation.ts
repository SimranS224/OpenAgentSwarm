import arrivals from "./arrivals.json";

export type Policy = { pools: number[]; prefer?: number[] };
export const baseline = { pools: [1,1,1,1,1] };
export const scenarios = ["Sample arrivals", "25% faster arrivals", "20% longer visits"];
export const repeats = 12;

export function validate(input: unknown): Policy {
  const pools = (input as Policy)?.pools;
  if (!Array.isArray(pools) || Object.keys(input as object).some(k=>k!=="pools" && k!=="prefer") ||
      pools.length > 5 || !pools.every(n => Number.isInteger(n) && n > 0) ||
      pools.reduce((a,b)=>a+b,0) !== 5)
    throw Error('Use only "pools" with positive whole numbers adding up to 5.');
  const prefer=(input as Policy).prefer;
  if (prefer!==undefined && (!Array.isArray(prefer) || prefer.length!==5 ||
    !prefer.every(n=>Number.isInteger(n) && n>=1 && n<=pools.length)))
    throw Error("Give one valid pool number for each of the five priority groups.");
  return {pools,prefer};
}

type Visit = { at:number; level:number; duration:number };
export function visits(seed:number, scenario:number): Visit[] {
  // Draw once per arrival, independent of service order.
  let state = seed;
  return arrivals.map(([at,level])=>{
    state = (Math.imul(state,1664525)+1013904223) >>> 0;
    return {level, at:Math.round(at*(scenario===1 ? .8 : 1)),
      duration:Math.round((600+state/2**32*1440)*(scenario===2 ? 1.2 : 1))};
  });
}

type Started = (visit:Visit, start:number, pool:number)=>void;

export function simulate(policy:Policy, input:Visit[], onStart?:Started) {
  const pools = validate(policy).pools.map(size=>({size,busy:[] as number[],line:[] as Visit[]}));
  const waits:number[][] = Array.from({length:6},()=>[]);
  let i=0, end=0;
  while (i<input.length || pools.some(p=>p.busy.length)) {
    const now=Math.min(input[i]?.at ?? Infinity,...pools.flatMap(p=>p.busy));
    for (const p of pools) p.busy=p.busy.filter(t=>t>now);
    while (input[i]?.at===now) {
      const load = (p:typeof pools[number])=>(p.busy.length+p.line.length)/p.size;
      const preferred=(policy.prefer?.[input[i].level-1] ?? 1)-1;
      const pool=pools.reduce((a,b)=>load(b)<load(a)?b:a,pools[preferred]);
      pool.line.push(input[i++]);
      pool.line.sort((a,b)=>a.level-b.level || a.at-b.at);
    }
    for (const p of pools) {
      while (p.busy.length<p.size && p.line.length) {
        const v=p.line.shift()!;
        onStart?.(v,now,pools.indexOf(p));
        waits[0].push(now-v.at);
        waits[v.level].push(now-v.at);
        end=Math.max(end,now+v.duration);
        p.busy.push(now+v.duration);
      }
    }
  }
  if (waits[0].length!==input.length) throw Error("Incomplete run");
  return {waits,end};
}

export function score(policy:Policy, firstSeed=1) {
  return scenarios.map((name,s)=>{
    const runs=Array.from({length:repeats},(_,i)=>simulate(policy,visits(firstSeed+i,s)));
    const samples=runs.map(r=>r.waits);
    const groups=samples[0].map((_,i)=>{
      const times=samples.flatMap(w=>w[i]).sort((a,b)=>a-b);
      const percentile=(p:number)=>times[Math.ceil(times.length*p)-1]/60;
      return {n:samples[0][i].length,median:percentile(.5),p95:percentile(.95),
        mean:times.reduce((a,b)=>a+b,0)/times.length/60};
    });
    return {name,groups};
  });
}

export function compare(policy:Policy, firstSeed=1) {
  const reference=score(baseline,firstSeed);
  const cases=score(policy,firstSeed).map(({name,groups},i)=>{
    const rows=groups.map((after,j)=>({before:reference[i].groups[j],after}));
    const better=rows[0].after.p95<rows[0].before.p95;
    const worse=rows.flatMap(({before,after},j)=>j && after.p95>before.p95?[j]:[]);
    return {name,rows,better,worse};
  });
  return {version:"flow-1",policy,firstSeed,repeats,cases,
    passes:cases.every(c=>c.better && !c.worse.length)};
}

// Labels for the replay only. Assign equivalent clinicians as they become free.
export function trace(policy:Policy, seed:number, scenario:number) {
  const slots=policy.pools.map(n=>Array<number>(n).fill(0));
  const events:(Visit & {pool:number; lane:number; start:number; finish:number})[]=[];
  const {end}=simulate(policy,visits(seed,scenario),(v,start,pool)=>{
    const lane=slots[pool].findIndex(t=>t<=start);
    if(lane<0) throw Error("No available clinician");
    const finish=start+v.duration;
    slots[pool][lane]=finish;
    events.push({...v,pool,start,finish,lane:lane+policy.pools.slice(0,pool).reduce((a,b)=>a+b,0)});
  });
  return {events,end};
}
