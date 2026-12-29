import { redirect } from "next/navigation";

export default async function Page({searchParams}:{searchParams:Promise<{task?:string}>}){
  redirect("/research/benchmarks#"+((await searchParams).task==="agreement"?"agreement":"tasks"));
}
