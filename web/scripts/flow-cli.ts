import {readFileSync} from "node:fs";
import {validate,compare} from "../app/research/discovery/simulation";
try {
  const [, , file, start="1"]=process.argv;
  const seed=Number(start);
  if (!file || !Number.isInteger(seed) || seed<1 || seed>4294967200)
    throw Error("Usage: node verify.mjs policy.json [firstSeed]");
  const result=compare(validate(JSON.parse(readFileSync(file,"utf8"))),seed);
  console.log(JSON.stringify(result,null,2));
  if (!result.passes) process.exitCode=1;
} catch(error) {
  console.error((error as Error).message);
  process.exitCode=2;
}
