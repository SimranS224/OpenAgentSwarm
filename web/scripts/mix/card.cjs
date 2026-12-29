// Render the social preview with the same font and results as the study.
const { chromium } = require("playwright");
const fs = require("node:fs");
const path = require("node:path");
(async()=>{
  const browser=await chromium.launch();
  try {
    const page=await browser.newPage({viewport:{width:1200,height:630}});
    await page.setContent(`<!doctype html><style>
    *{box-sizing:border-box}
    body{margin:0;background:#090c11;color:#f3f5f9;padding:56px 70px;font:25px -apple-system,BlinkMacSystemFont,Arial,sans-serif}
    header,footer,.row{display:flex;align-items:center;justify-content:space-between}
    header{color:#afbdcd;font-weight:500}
    header b{color:#ffbf41}
    h1{font-size:65px;letter-spacing:-2.6px;margin:28px 0 36px}
    .row{padding:20px 0;border-top:1px solid #303845}
    .row b{width:280px;font-weight:550;font-size:28px}
    .row span{font-size:23px;color:#aebccd;width:126px;text-align:right}
    .row strong{width:144px;text-align:right;font-size:26px}
    .blocks{display:flex;gap:5px}
    i{display:block;border-radius:3px;background:#ffbf41;width:16px;height:32px}
    .other i{background:#64b7eb}
    footer{border-top:1px solid #303845;padding-top:28px;color:#b6c0d0;margin-top:12px}
    footer b{color:#f3f5f9}
    </style><header><b>Open Swarm</b> Hospital comparisons · Synthetic data</header>
    <h1>576 votes. B won every time.</h1>
    ${["Qwen 2.5","SmolLM2","Llama 3.2"].map((m,i)=>`<div class="row ${i===2?'other':''}"><b>${m}</b><div class="blocks">${"<i></i>".repeat(24)}</div><strong>${i===2?"A":"B"}</strong><span>576 / 576</span></div>`).join("")}
    <footer><span>Accuracy &nbsp; <b>50%</b></span><span>Correct under both labelings &nbsp; <b>0 / 288</b></span></footer>`);
    await page.screenshot({path:path.resolve("public/research/mix-card.png")});
  } finally {await browser.close()}
})();
