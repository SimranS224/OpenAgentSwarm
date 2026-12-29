import {expect,test} from "@playwright/test";

test("Label swap, rate comparison and reproducible task",async({page,request})=>{
  await page.goto("/research/discovery");
  await page.getByRole("link",{name:"Label swap test"}).click();
  const demo=page.getByRole("region",{name:"Try the first comparison"});
  await expect(demo).toContainText("42.5%");
  await expect(demo).toContainText("B · Maple");
  await demo.getByRole("button",{name:/Swap A and B/}).click();
  await expect(demo.getByText("B · Cedar",{exact:true})).toHaveCount(2);
  await demo.getByText("Show unadjusted rates").click();
  await expect(demo).toContainText("59.7%");
  await expect(demo).toContainText("32.3%");
  await demo.getByText("Restore the 50/50 mix").click();
  await expect(demo).toContainText("49.5%");
  await expect(page.getByRole("table")).toContainText("SmolLM2");
  expect(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth)).toBe(true);
  const file=await request.get("/research/case-mix.zip");
  expect((await file.body()).subarray(0,2).toString()).toBe("PK");
});
