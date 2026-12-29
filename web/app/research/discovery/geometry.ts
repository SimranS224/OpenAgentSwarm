import examples from "@/data/research/rectangles/examples.json";

export type Pattern={n:number;points:number[][]};

function signature({n,points}:Pattern){
  const keys:string[]=[];
  let board=points;
  for(let turn=0;turn<4;turn++){
    keys.push(board.map(([x,y])=>n*x+y).sort((a,b)=>a-b).join(","));
    keys.push(board.map(([x,y])=>n*y+x).sort((a,b)=>a-b).join(","));
    board=board.map(([x,y])=>[n-1-y,x]);
  }
  return keys.sort()[0];
}
const known=new Set(examples.map(signature));

export function check(value:unknown){
  const {n,points}=(value??{}) as Pattern;
  if(!Number.isInteger(n)||n<2||n%2!==0) throw Error("Use an even grid size of at least 2.");
  if(n>128) throw Error("For grids over 128 use the Python checker in the kit.");
  if(!Array.isArray(points)||points.length!==2*n) throw Error("Expected "+(2*n)+" points.");
  if(points.some(p=>!Array.isArray(p)||p.length!==2||p.some(v=>!Number.isInteger(v)||v<0||v>=n))) throw Error("Use integer pairs from 0 to "+(n-1)+".");
  if(new Set(points.map(([x,y])=>n*x+y)).size!==points.length) throw Error("A point occurs twice.");
  const rows=Array.from({length:n},()=>[] as number[]);
  const cols=Array.from({length:n},()=>[] as number[]);
  for(const [x,y] of points){rows[y].push(x);cols[x].push(y)}
  if([...rows,...cols].some(r=>r.length!==2))throw Error("Every row and column needs two points.");
  if(cols.some(([a,b])=>rows[a].some(x=>!rows[b].includes(x)))) throw Error("The row and column links do not all close into rectangles.");
  for(let i=0;i<points.length;i++){
    const [a,b]=points[i];
    for(let j=i+1;j<points.length;j++){
      const [c,d]=points[j];
      for(let k=j+1;k<points.length;k++){
        const [x,y]=points[k];
        if((c-a)*(y-b)===(d-b)*(x-a))throw Error("Three points line up at "+[points[i],points[j],points[k]].map(p=>"("+p.join(", ")+")").join(", ")+".");
      }
    }
  }
  return {pattern:{n,points},known:known.has(signature({n,points}))};
}
