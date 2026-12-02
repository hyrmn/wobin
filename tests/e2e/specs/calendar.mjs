// Calendar at /: month nav, day selection, status buttons, month counts.
// Runs at 390px (mobile: fixed state bar) and 1280px (desktop: state panel);
// t.stateSel picks the container that is visible at the current viewport.

const MONTH = "2026-06"; // June 2026: starts on a Monday, 30 days
const DATE = "2026-06-10"; // a Wednesday
const ALT = "2026-06-17"; // another Wednesday, for the persistence test

const cell = (date) => `[data-date="${date}"]`;
const stateBtn = (t, status) => `${t.stateSel} .state-btn--${status}`;
const selectedLabel = (t) => `${t.stateSel} .state-label strong`;
// Legend li order: home, office, vacation, sick, weekend, not set.
const legendCount = (status) => {
  const idx = { home: 1, office: 2, vacation: 3, sick: 4 }[status];
  return `ul.legend li:nth-child(${idx}) .legend-count`;
};

export default {
  name: "calendar",
  base: "main",
  tests: [
    {
      name: "set, overwrite and clear a day",
      fn: async (t) => {
        t.open(`${t.base}/?month=${MONTH}`);
        t.expectVisible(cell(DATE));

        // Normalise: clear whatever a previous run may have left here.
        t.click(cell(DATE));
        t.expectText(selectedLabel(t), "10 Jun");
        t.click(stateBtn(t, "clear"));
        t.expectAttr(cell(DATE), "data-status", "");
        // Clear resets the selection too, so no deselect tap is needed.
        t.expectText(selectedLabel(t), "no day picked");

        // Baseline server-rendered legend counts for this month.
        const officeBefore = Number(t.getText(legendCount("office")));
        const homeBefore = Number(t.getText(legendCount("home")));

        // Tap day, then tap a status: the grid is swapped with the new status.
        t.click(cell(DATE));
        t.expectText(selectedLabel(t), "10 Jun");
        t.click(stateBtn(t, "office"));
        t.expectAttr(cell(DATE), "data-status", "office");
        await t.expectAttrIncludes(cell(DATE), "class", "day--office");
        t.expectText(legendCount("office"), String(officeBefore + 1));

        // Overwrite with a second status. The selection survives the htmx
        // swap, so no re-tap of the day is needed.
        t.click(stateBtn(t, "home"));
        t.expectAttr(cell(DATE), "data-status", "home");
        await t.expectAttrIncludes(cell(DATE), "class", "day--home");
        t.expectText(legendCount("office"), String(officeBefore));
        t.expectText(legendCount("home"), String(homeBefore + 1));

        // Clear removes the status again.
        t.click(stateBtn(t, "clear"));
        t.expectAttr(cell(DATE), "data-status", "");
        await t.expectAttrIncludes(cell(DATE), "class", "day--none");
        t.expectText(legendCount("home"), String(homeBefore));
      },
    },
    {
      name: "tapping a day twice deselects it",
      fn: async (t) => {
        t.open(`${t.base}/?month=${MONTH}`);

        t.click(cell(ALT));
        t.expectText(selectedLabel(t), "17 Jun");
        t.expectEnabled(stateBtn(t, "office"), true);

        t.click(cell(ALT));
        t.expectText(selectedLabel(t), "no day picked");
        t.expectEnabled(stateBtn(t, "office"), false);
      },
    },
    {
      name: "month navigation swaps the grid",
      fn: async (t) => {
        t.open(`${t.base}/?month=${MONTH}`);
        t.expectText("h1.page-title", "June 2026");
        t.expectVisible(cell("2026-06-01"));
        t.waitFn(
          `document.querySelector('[data-date]').getAttribute('data-date') === '2026-06-01'`,
        );

        t.click('a[aria-label="Next month"]');
        t.expectText("h1.page-title", "July 2026");
        t.waitFn(
          `document.querySelector('[data-date]').getAttribute('data-date') === '2026-07-01'`,
        );

        t.click('a[aria-label="Previous month"]');
        t.expectText("h1.page-title", "June 2026");
      },
    },
    {
      name: "a set status persists across reload",
      fn: async (t) => {
        t.open(`${t.base}/?month=${MONTH}`);

        t.click(cell(ALT));
        t.click(stateBtn(t, "vacation"));
        t.expectAttr(cell(ALT), "data-status", "vacation");

        const vacBefore = Number(t.getText(legendCount("vacation")));
        t.reload();
        t.expectAttr(cell(ALT), "data-status", "vacation");
        await t.expectAttrIncludes(cell(ALT), "class", "day--vacation");
        t.expectText(legendCount("vacation"), String(vacBefore));

        // Leave the month clean.
        t.click(cell(ALT));
        t.click(stateBtn(t, "clear"));
        t.expectAttr(cell(ALT), "data-status", "");
      },
    },
  ],
};
