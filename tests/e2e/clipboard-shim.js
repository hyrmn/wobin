/* Registered via `agent-browser --init-script` at browser launch, so it runs
 * before any page script. Headless Chrome denies navigator.clipboard by
 * default (no way to grant permissions from the CLI), so the shim records
 * writeText payloads on the window and serves them back from readText. The
 * settings spec asserts the app hands the exact token to the clipboard API;
 * nothing else in the suite touches the clipboard. */
(() => {
  let captured = "";
  try {
    Object.defineProperty(window, "__e2eClipboard", {
      get: () => captured,
    });
  } catch (_) {
    /* read via the getter below if defineProperty fails */
  }
  if (navigator.clipboard && navigator.clipboard.writeText) {
    navigator.clipboard.writeText = (text) => {
      captured = String(text);
      return Promise.resolve();
    };
  }
  if (navigator.clipboard && navigator.clipboard.readText) {
    navigator.clipboard.readText = () => Promise.resolve(captured);
  }
})();
