import {expect,test} from "@playwright/test";

for (const width of [360,390,1024,1440]) {
  test("studies, evidence and direct downloads on one page at "+width,async ({page})=>{
    await page.setViewportSize({width,height:840});
    await page.goto("/research/benchmarks");
    await expect(page.locator("main details, main select")).toHaveCount(0);
    await expect(page.getByRole("heading",{level:1})).toHaveText("Benchmarks");
    await expect(page.locator("#voters figure")).toContainText("70");
    await expect(page.locator("#order-study figure")).toContainText("22");
    const task=page.locator('a[download="rediscovery.json"]');
    await expect(task).toBeVisible();
    expect(decodeURIComponent(await task.getAttribute("href")??"")).not.toContain("nowak26");
    await expect(page.locator('a[download="discovery.json"]')).toBeVisible();
    await page.locator("#voters a").click();
    await expect(page).toHaveURL(/#voting-method$/);
    await expect(page.getByText("Model voting",{exact:true})).toBeInViewport();
    const votes=page.locator('a[download="reviewers.json"]');
    const data=JSON.parse(decodeURIComponent((await votes.getAttribute("href"))!.split(",")[1]));
    expect(data.runs.flat()).toHaveLength(300);
    expect(data.result.fixed).toBe(2);
    expect(data.result.broken).toBe(7);
    await expect(page.locator("#voting-method tr").filter({hasText:"Unanimous"}).getByText("64",{exact:true})).toBeVisible();
    await expect(page.getByText("10 · 71.4%")).toBeVisible();
    await page.getByRole("checkbox",{name:/passing file/}).check();
    await expect(page.getByText("6 · 60.0%")).toBeVisible();
    for(const theme of ["Light","Dark"]){
      await page.getByRole("button",{name:/^Theme:/}).click();
      await page.getByRole("menuitemradio",{name:theme}).click();
      expect(await page.locator("#voters p").evaluate(p=>parseFloat(getComputedStyle(p).fontSize))).toBeGreaterThanOrEqual(17);
      expect(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth)).toBe(true);
      expect(await page.locator("main table").evaluateAll(ts=>ts.every(t=>t.scrollWidth<=t.parentElement!.clientWidth+1))).toBe(true);
    }
  });
}

test("search, clear and offline paper screening",async ({page})=>{
  await page.route("**/research/discovery/papers",route=>route.fulfill({status:503,body:"offline"}));
  await page.goto("/research/benchmarks");
  const search=page.getByRole("searchbox",{name:"Search benchmarks"});
  await search.fill("majority");
  await expect(page.locator("#order-study")).toHaveCount(0);
  await expect(page.locator("#voters")).toBeVisible();
  await search.fill("empty query here");
  await page.getByRole("button",{name:"Clear search"}).click();
  await expect(page.getByText(/Saved snapshot/)).toBeVisible();
  const link=page.getByRole("link",{name:/Review JSON for/}).first();
  const data=JSON.parse(decodeURIComponent((await link.getAttribute("href"))!.split(",")[1]));
  expect(data.status).toBe("unreviewed");
  expect(data.source).toMatch(/^https:\/\/pubmed.ncbi.nlm.nih.gov\/\d+\/$/);
});

test("study bookmarks lead to the correct section",async ({page})=>{
  for(const [path,hash] of [["/answer-order","order-study"],["/voting","voters"],["/tasks?task=agreement","agreement"],["#paper-heading","paper-heading"]]){
    await page.goto("/research/discovery"+path);
    await expect(page).toHaveURL(new RegExp("/benchmarks#"+hash+"$"));
    await expect(page.locator("#"+hash)).toBeInViewport();
  }
});

test("hidden lemma gallery, candidate checks, task partition and benchmark link",async ({page})=>{
  await page.goto("/research/discovery/geometry");
  await expect(page.getByRole("heading",{name:/16th pattern/})).toBeVisible();
  await expect(page.locator("main details,main select")).toHaveCount(0);
  await page.getByRole("button",{name:"Next pattern"}).click();
  await expect(page.getByText(/Example 10 of 15/)).toBeVisible();
  const link=page.locator('a[download="pattern.json"]');
  const candidate=decodeURIComponent((await link.getAttribute("href"))!.split(",")[1]);
  const upload=page.locator('input[type=file]');
  await upload.setInputFiles({name:"example.json",mimeType:"application/json",buffer:Buffer.from(candidate)});
  await expect(page.getByText(/matches one of the 15/)).toBeVisible();
  await upload.setInputFiles({name:"bad.json",mimeType:"application/json",buffer:Buffer.from('{"n":4,"points":[]}')});
  await expect(page.getByText(/Expected 8 points/)).toBeVisible();
  const part=page.getByRole("spinbutton");
  await part.fill("16");
  await expect(page.getByText("Agent task ↓")).toHaveCount(0);
  await part.fill("7");
  const task=JSON.parse(decodeURIComponent((await page.getByText("Agent task ↓").getAttribute("href"))!.split(",")[1]));
  expect(task.command).toContain("--search 28 --parts 16 --part 7");
  await expect(page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth)).resolves.toBe(true);
  await page.getByText("AI benchmarks →").click();
  await expect(page.getByRole("heading",{level:1})).toHaveText("Benchmarks");
});

test("patient flow compares queues, replays and rejects invalid capacity",async({page})=>{
  await page.goto("/research/discovery/queues");
  await expect(page.getByRole("heading",{level:1})).toContainText("five clinicians");
  await expect(page.getByRole("button",{name:/Sample arrivals/})).toContainText("9.2");
  await page.getByRole("button",{name:/faster arrivals/}).click();
  await expect(page.getByText(/percentile for group 5/)).toBeVisible();
  await page.getByRole("button",{name:"Four lines"}).click();
  await page.getByRole("button",{name:/Use seeds 101/}).click();
  await expect(page.getByText(/Passed all three/)).toBeVisible();
  const load=async(pools:number[])=>page.locator("article input[type=file]").setInputFiles({name:"policy.json",mimeType:"application/json",buffer:Buffer.from(JSON.stringify({pools}))});
  await load([6]);
  await expect(page.locator("article [role=alert]")).toBeVisible();
  await load([5]);
  await expect(page.locator("article [role=alert]")).toHaveCount(0);
  const report=await page.locator('a[download="report.json"]').getAttribute("href");
  expect(JSON.parse(decodeURIComponent(report!.split(",")[1])).firstSeed).toBe(101);
  expect(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth)).toBe(true);
});

test("Québec forecast discloses stronger baselines and provides a frozen replay",async({page})=>{
  await page.goto("/research/discovery");
  await expect(page.getByText(/One rule won at 22 of 22/)).toBeVisible();
  await page.getByRole("button",{name:"Recent average"}).click();
  await expect(page.getByText(/One rule won at 13 of 22/)).toBeVisible();
  const slider=page.getByRole("slider",{name:"Explore emergency departments"});
  await slider.press("End");
  await slider.press("ArrowLeft");
  await expect(slider).toHaveAttribute("aria-valuetext",/higher error/);
  await slider.press("Home");
  await expect(slider).toHaveAttribute("aria-valuetext",/GATINEAU.*lower error/);
  await page.getByRole("button",{name:"Hourly model"}).click();
  await expect(page.getByText(/Almost identical errors/)).toBeVisible();
  const download=page.waitForEvent("download");
  await page.getByText(/Download benchmark/).click();
  expect((await download).suggestedFilename()).toBe("quebec.zip");
  expect(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth)).toBe(true);
  await page.getByRole("link",{name:"Queue simulator",exact:true}).click();
  await expect(page.getByRole("heading",{level:1})).toContainText("five clinicians");
});

for (const path of ["/"]) {
  test("featured Québec benchmark on "+path,async({page})=>{
    await page.goto(path);
    const feature=page.getByRole("region",{name:/Which ER queue will grow/});
    await expect(feature).toContainText("15 / 19");
    await expect(feature.getByRole("link",{name:/Try the challenge/})).toHaveAttribute("href","/research/noon");
    expect(await feature.evaluate(el=>el.scrollWidth<=el.clientWidth)).toBe(true);
    await feature.getByRole("link",{name:/Forecast study/}).click();
    await expect(page.getByRole("heading",{level:1})).toContainText("forecast ER queues");
  });
}

test("replay preserves the clock across layouts and completes every visit", async({page})=>{
  await page.goto("/research/discovery/queues");
  const replay=page.getByRole("group",{name:"Simulated patient flow"});
  const time=replay.getByRole("slider");
  const totals=async()=>replay.locator("b").evaluateAll(nodes=>nodes.map(n=>Number(n.textContent)));
  await expect(time).toHaveValue("99720");
  await page.getByRole("button",{name:"Five separate"}).click();
  await expect(time).toHaveValue("99720");
  await replay.getByRole("button",{name:"Play"}).click();
  await expect.poll(async()=>Number(await time.inputValue())).toBeGreaterThan(99720);
  await replay.getByRole("button",{name:"Pause"}).click();
  const [n,w,a,d]=await totals();
  expect(w+a+d).toBe(n);
  await time.press("End");
  await expect.poll(totals).toEqual([840,0,0,840]);
  await expect(replay.getByRole("button",{name:"Replay"})).toBeVisible();
});

test("original visualizER shows concurrent queues and patient progress", async({page})=>{
  await page.goto("/research/discovery#visualizer");
  const demo=page.locator("#visualizer");
  await expect(demo).toBeInViewport();
  await expect(demo.getByRole("button",{name:/Patient 6,/})).toHaveCount(2);
  await demo.getByRole("button",{name:/Patient 1,/}).click();
  await expect(demo).toContainText("Patient 1 · At x-ray");
  const time=demo.getByRole("slider");
  await demo.getByRole("button",{name:/Run/}).click();
  await expect.poll(async()=>Number(await time.inputValue())).toBeGreaterThan(18);
  await demo.getByRole("button",{name:"Pause"}).click();
  await time.press("End");
  await expect(demo).toContainText("Patient 1 · Finished");
  await expect(demo.getByRole("button",{name:/Patient /})).toHaveCount(0);
  expect(await demo.evaluate(el=>el.scrollWidth<=el.clientWidth)).toBe(true);
});

test("capacity comparison reveals unequal waits at equal totals",async({page})=>{
  await page.goto("/research/discovery/flow");
  const app=page.getByRole("region",{name:"Compare patient journeys"});
  await expect(app).toContainText("108");
  await expect(app).toContainText("1 / 9");
  await expect(app).toContainText("0 min → 3 min");
  await app.getByRole("button",{name:"Layout B"}).click();
  await expect(app).toContainText("108");
  await expect(app).toContainText("0 / 9");
  await app.getByRole("checkbox").check();
  await expect(app).toContainText("Total waiting matches");
  await app.getByRole("button",{name:"Next layout"}).click();
  await app.getByRole("slider").press("End");
  await expect(app).toContainText("Finished");
  expect(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth)).toBe(true);
});

test("morning challenge scores historical picks including ties",async({page})=>{
  await page.goto("/research/noon");
  await expect(page.getByRole("status").filter({hasText:/biggest increase/})).toHaveCount(0);
  for(let i=0;i<19;i++){
    await page.getByRole("button",{name:/Jewish General/}).click();
    if(i===0)await expect(page.getByText(/went from 9 to 41/)).toBeVisible();
    if(i<18)await page.getByRole("button",{name:/Next morning/}).click();
  }
  await expect(page.getByText(/You scored 15/)).toBeVisible();
  await page.getByRole("button",{name:"Play again"}).click();
  await expect(page.getByText("0 correct in 0 picks")).toBeVisible();
  expect(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth)).toBe(true);
});

test("noon results show the baseline, both voting rounds and panel coverage",async({page})=>{
  await page.goto("/research/noon");
  await page.getByRole("link",{name:"Model results"}).click();
  await expect(page.getByRole("heading",{level:1})).toContainText("three models");
  await expect(page.getByText("15 out of 19",{exact:true})).toBeVisible();
  await expect(page.getByRole("row",{name:/Historical rule/})).toContainText("151515");
  await expect(page.getByRole("row",{name:/Vote after review/})).toBeVisible();
  await expect(page.getByRole("row",{name:/Qwen \+ Llama/})).toBeVisible();
  await expect(page.getByRole("link",{name:/Download prompts/})).toHaveAttribute("href","/research/flow/noon-results.zip");
  expect(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth)).toBe(true);
});

test("tasks lead to replayable findings and research records",async ({page,request})=>{
  await page.goto("/research");
  await expect(page.locator("main h3").first()).toBeInViewport();
  await page.getByRole("navigation",{name:"Research sections"}).getByText("Findings").click();
  await expect(page.getByRole("heading",{name:"Research findings"})).toBeVisible();
  await expect(page.locator("main figure")).toContainText("91.3 ms");
  await expect(page.locator("main details")).toHaveCount(0);
  expect(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth)).toBe(true);
  const url=await page.getByRole("link",{name:/Download timings/}).getAttribute("href");
  const zip=await request.get(url!);
  expect((await zip.body()).subarray(0,2).toString()).toBe("PK");
  await page.getByText("Inspect the file choices", {exact:false}).click();
  await expect(page.getByText(/94 of 96 calls/)).toBeVisible();
  expect(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth)).toBe(true);
});
