"use client";

import { usePathname } from "next/navigation";

import { IntentLink } from "@/components/IntentLink";
import s from "./Hub.module.css";

const primary = [["Tasks","/research"],["Findings","/research/findings"],["Memory","/research/memory"],["Propose","/research/propose"],["Verifiers","/research/verifiers"]];
const secondary = [["Guide","/research/contribute"],["Roles","/research/roles"],["Contributors","/research/contributors"],["CLI","/research/cli"],["About","/about"],["Galaxy","/"]];

export function ResearchNav({children}: {children: React.ReactNode}) {
  const path = usePathname();
  const study = /^\/research\/(discovery|benchmarks|noon|records)(\/|$)/.test(path);
  const current=(url:string)=>path===url || (study && url==="/research/findings") || (url!=="/" && url!=="/research" && path.startsWith(url+"/"));
  const link=([label,url]:string[])=><IntentLink key={url} href={url} aria-current={current(url)?"page":undefined}>{label}</IntentLink>;
  return <div className={s.hub} data-research="">
    <div className={s.bar}>
      <div className={s.inner}>
        <nav aria-label="Research sections">{primary.map(link)}</nav>
      </div>
    </div>
    <div className={s.content} data-index={path==="/research"}>{children}</div>
    <nav className={s.resources} aria-label="Research resources">{secondary.map(link)}</nav>
  </div>;
}
