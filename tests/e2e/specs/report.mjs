// /report: year table with per-month counts and the CSV download.
// The year 2025 is owned by this spec: it seeds Mon 3 - Wed 5 March 2025
// (3 office days) through the real /bulk UI and asserts the report matches.
// No other spec writes to 2025.

const YEAR = 2025;

async function seedMarch(t) {
  t.open(`${t.base}/bulk`);
  t.fill("#from-0", "2025-03-03");
  t.fill("#to-0", "2025-03-05");
  t.selectByValue("#status-0", "office");
  t.findRole("button", "click", "Apply ranges");
  t.expectVisible(".result-card");
  t.expectTextContains(".result-card", "Done");
  t.expectTextContains(".result-card", "3 day(s)");
}

export default {
  name: "report",
  base: "main",
  tests: [
    {
      name: "year table shows seeded month counts",
      fn: async (t) => {
        await seedMarch(t);

        t.open(`${t.base}/report?year=${YEAR}`);
        t.expectText("h1.page-title", `Report ${YEAR}`);

        await t.expectCount("#report-rows tr", 12);

        // March is the third row: 0 home, 3 office, 0 vacation, 0 sick.
        const march = "#report-rows tr:nth-child(3)";
        t.expectAttr(march, "data-office", "3");
        const cells = t.evalJS(
          `Array.from(document.querySelectorAll('#report-rows tr')[2].querySelectorAll('td')).map(td => td.textContent.trim())`,
        );
        const want = ["0", "3", "0", "0"];
        if (JSON.stringify(cells) !== JSON.stringify(want)) {
          throw new Error(`march cells ${JSON.stringify(cells)} !== ${JSON.stringify(want)}`);
        }

        // The footer totals are the client-side sum of the month rows.
        for (const key of ["home", "office", "vacation", "sick"]) {
          const sum = t.evalJS(
            `Array.from(document.querySelectorAll('#report-rows tr')).reduce((acc, tr) => acc + Number(tr.dataset['${key}'] ?? 0), 0)`,
          );
          t.expectText(`[data-total="${key}"]`, String(sum));
        }
        t.expectText('[data-total="office"]', "3");

        // Year navigation steps by one year in each direction.
        t.click('a[aria-label="Next year"]');
        t.expectText("h1.page-title", "Report 2026");
        t.click('a[aria-label="Previous year"]');
        t.expectText("h1.page-title", `Report ${YEAR}`);
      },
    },
    {
      name: "CSV download responds and matches the table",
      fn: async (t) => {
        await seedMarch(t);

        t.open(`${t.base}/report?year=${YEAR}`);
        t.expectAttr('a[href^="/report.csv"]', "href", `/report.csv?year=${YEAR}`);

        // A fetch from the page shares the browser session cookies, so the
        // CSV link is requested exactly as a browser would.
        const res = t.evalJS(
          `fetch('/report.csv?year=${YEAR}').then(async r => ({status: r.status, type: r.headers.get('content-type'), body: await r.text()}))`,
        );
        if (res.status !== 200) throw new Error(`CSV status ${res.status} !== 200`);
        if (!String(res.type).includes("text/csv")) {
          throw new Error(`CSV content-type ${res.type} is not text/csv`);
        }
        for (const part of [
          "month,home,office,vacation,sick",
          "March,0,3,0,0",
          "Total,0,3,0,0",
        ]) {
          if (!res.body.includes(part)) {
            throw new Error(`CSV body lacks ${JSON.stringify(part)}`);
          }
        }
      },
    },
  ],
};
