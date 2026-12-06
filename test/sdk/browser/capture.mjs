import { readFileSync } from "node:fs";
import { runInThisContext } from "node:vm";

const [bundle, mode, dsn] = process.argv.slice(2);
if (!bundle || !["typeerror", "rejection", "message"].includes(mode) || !dsn) {
  throw new Error("Usage: node capture.mjs BUNDLE typeerror|rejection|message DSN");
}

const nativeFetch = globalThis.fetch;
globalThis.fetch = (url, options) => nativeFetch(url, {
  ...options,
  headers: { ...options?.headers, Origin: "http://127.0.0.1:8086" },
});

const actions = new Map();
globalThis.window = globalThis;
globalThis.location = new URL("http://127.0.0.1:8086/");
globalThis.location.searchParams.set("dsn", dsn);
globalThis.document = {
  getElementById: (id) => ({
    addEventListener: (_name, action) => actions.set(id, action),
  }),
};
runInThisContext(readFileSync(bundle, "utf8"), { filename: "sentry-fixture-bundle.js" });
const originalInit = globalThis.Sentry.init;
globalThis.Sentry.init = (options) => originalInit({ ...options, defaultIntegrations: false });
const originalCaptureException = globalThis.Sentry.captureException;
globalThis.Sentry.captureException = (error, hint) => {
  error.stack = error.stack.split("\n").filter(
    (line, i) => i === 0 || line.includes("127.0.0.1:8086"),
  ).join("\n");
  return originalCaptureException(error, hint);
};
runInThisContext(readFileSync(new URL("app.3f9a1c.js", import.meta.url), "utf8"), {
  filename: "http://127.0.0.1:8086/app.3f9a1c.js",
});

process.on("unhandledRejection", (error) => {
  Sentry.captureException(error, { mechanism: { type: "onunhandledrejection", handled: false } });
});
try {
  actions.get(mode)();
} catch (error) {
  Sentry.captureException(error, { mechanism: { type: "onerror", handled: false } });
}
await new Promise((resolve) => setImmediate(resolve));
if (!await Sentry.flush(5000)) {
  throw new Error("Sentry did not flush the fixture");
}
