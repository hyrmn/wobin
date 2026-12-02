// /bulk: date-range rows, the incomplete-row guard, and CSV import.
// Range dates are in November 2026 (Mon 2 - Fri 6 are all weekdays; the
// 10th/11th are Tue/Wed). No other spec touches November 2026.
import { writeFileSync, mkdtempSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";

const removeRow = (i) =>
  `xpath=//div[contains(@class,"range-row")][${i + 1}]//button[normalize-space()="Remove row"]`;

export default {
  name: "bulk",
  base: "main",
  tests: [
    {
      name: "add and remove range rows",
      fn: async (t) => {
        t.open(`${t.base}/bulk`);
        await t.expectCount(".range-row", 1);

        t.findRole("button", "click", "Add another row");
        await t.expectCount(".range-row", 2);
        t.expectVisible("#from-1");

        t.activate(removeRow(1));
        await t.expectCount(".range-row", 1);
        await t.expectCount("#from-1", 0);
      },
    },
    {
      name: "incomplete row guard blocks the request and shows the alert",
      fn: async (t) => {
        // Every POST to /bulk/ranges is counted; the guard must prevent all.
        t.open(`${t.base}/bulk`);
        t.networkClear();
        // Row 1 filled, row 2 left empty, row 3 filled: the guard only fires
        // when an empty row sits ABOVE a filled one (a trailing empty row is
        // dropped by design, both client and server).
        t.fill("#from-0", "2026-11-02");
        t.fill("#to-0", "2026-11-04");
        t.selectByValue("#status-0", "office");
        t.findRole("button", "click", "Add another row");
        t.findRole("button", "click", "Add another row");
        t.fill("#from-2", "2026-11-05");
        t.fill("#to-2", "2026-11-06");
        t.selectByValue("#status-2", "office");

        t.findRole("button", "click", "Apply ranges");

        t.expectVisible("[data-bulk-error]");
        t.expectTextContains(
          "[data-bulk-error]",
          "Row 2 is empty. Fill it in or remove it before the row below.",
        );
        await t.expectCount(".result-card", 0);
        // The htmx:configRequest guard runs synchronously on submit; give any
        // (wrongly) fired request a moment to surface before asserting none.
        await new Promise((r) => setTimeout(r, 300));
        const posts = t.networkRequests("/bulk/ranges", "POST");
        if (posts.length !== 0) {
          throw new Error(`guard leaked ${posts.length} POST(s) to /bulk/ranges`);
        }

        // Removing the empty row unblocks the submit.
        t.click(removeRow(1));
        t.findRole("button", "click", "Apply ranges");

        t.expectVisible(".result-card");
        t.expectTextContains(".result-card", "Done");
        t.expectTextContains(".result-card", "Applied");
        // Mon 2 - Fri 6 November 2026, weekends skipped: 5 days.
        t.expectTextContains(".result-card", "5 day(s)");
        await t.expectAttrNotIncludes(".result-card", "class", "is-error");
      },
    },
    {
      name: "CSV upload happy path",
      fn: async (t) => {
        t.open(`${t.base}/bulk`);

        const csv = "date,status\n2026-11-10,vacation\n2026-11-11,vacation\n";
        const dir = mkdtempSync(path.join(tmpdir(), "wobin-csv-"));
        const file = path.join(dir, "e2e-import.csv");
        writeFileSync(file, csv);
        t.upload("#csv-file", file);
        t.findRole("button", "click", "Upload CSV");

        t.expectVisible(".result-card");
        t.expectTextContains(".result-card", "Done");
        t.expectTextContains(".result-card", "Applied");
        t.expectTextContains(".result-card", "2 day(s)");
        await t.expectAttrNotIncludes(".result-card", "class", "is-error");
      },
    },
  ],
};
