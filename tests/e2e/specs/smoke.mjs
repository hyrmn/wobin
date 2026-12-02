// Minimal smoke coverage for the scaffold. The qa agent extends these specs
// (never duplicates them) as features land.

export default {
  name: "smoke",
  base: "main",
  tests: [
    {
      name: "login page renders",
      fn: async (t) => {
        t.open(`${t.base}/login`);
        t.expectText("h1.page-title", "Sign in");
      },
    },
    {
      name: "calendar renders a month grid",
      fn: async (t) => {
        t.open(`${t.base}/`);
        t.expectVisible("[data-date]");
      },
    },
  ],
};
