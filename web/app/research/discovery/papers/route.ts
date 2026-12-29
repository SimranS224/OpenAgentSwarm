import snapshot from "@/data/research/discovery/papers.json";

export const dynamic = "force-dynamic";

type RecordRow = {id:string; title:string; firstPublicationDate:string; journalTitle:string; source:string};
export async function GET() {
  const now = Date.now();
  const day = (time:number) => new Date(time).toISOString().slice(0,10);
  const checked = day(now);
  const start = day(now-365*86400000);
  const query = 'TITLE_ABS:"large language models" AND (TITLE_ABS:"position bias" OR TITLE_ABS:"order bias" OR TITLE_ABS:"option order" OR TITLE_ABS:"answer order" OR TITLE_ABS:"positional bias") AND FIRST_PDATE:['+start+' TO '+checked+'] AND SRC:MED sort_date:y';
  const url = new URL("https://www.ebi.ac.uk/europepmc/webservices/rest/search");
  url.search = new URLSearchParams({query,format:"json",pageSize:"12"}).toString();
  try {
    const response = await fetch(url,{signal:AbortSignal.timeout(8000),cache:"no-store"});
    if (!response.ok) throw Error("Index unavailable");
    const records:RecordRow[] = (await response.json()).resultList.result;
    const papers = records.filter(r=>r.source==="MED" && /^\d+$/.test(r.id) && typeof r.title==="string" &&
      typeof r.journalTitle==="string" && r.firstPublicationDate>=start && r.firstPublicationDate<=checked)
      .map(r=>({id:r.id,title:r.title,date:r.firstPublicationDate,journal:r.journalTitle}));
    return Response.json({papers,checked,fallback:false},{headers:{"Cache-Control":"public, s-maxage=86400, stale-while-revalidate=3600"}});
  } catch {
    return Response.json({...snapshot,fallback:true},{headers:{"Cache-Control":"public, s-maxage=300"}});
  }
}
