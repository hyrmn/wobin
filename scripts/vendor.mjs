// Vendors browser assets from node_modules into internal/server/web/assets/vendor/:
// htmx, Alpine, and the self-hosted woff2 font files (OFL-licensed).
import { copyFileSync, existsSync, mkdirSync } from "node:fs";
import { join } from "node:path";

// npm runs scripts from the package root.
const root = process.cwd();
const vendor = join(root, "internal/server/web/assets/vendor");
mkdirSync(join(vendor, "fonts"), { recursive: true });

const copies = [
  ["htmx.org/dist/htmx.min.js", "htmx.min.js"],
  ["alpinejs/dist/cdn.min.js", "alpine.min.js"],
];

for (const [from, to] of copies) {
  copyFileSync(join(root, "node_modules", from), join(vendor, to));
  console.log("vendored", to);
}

for (const font of ["poppins", "plus-jakarta-sans"]) {
  const dir = join(root, "node_modules", "@fontsource", font, "files");
  for (const w of ["400", "500", "600", "700"]) {
    const from = join(dir, `${font}-latin-${w}-normal.woff2`);
    if (existsSync(from)) {
      copyFileSync(from, join(vendor, "fonts", `${font}-latin-${w}.woff2`));
      console.log("vendored", `fonts/${font}-latin-${w}.woff2`);
    }
  }
}
