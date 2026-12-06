Sentry.init({
  dsn: new URLSearchParams(location.search).get("dsn"),
  environment: "fixture",
  release: "r1",
  integrations: (defaults) => defaults.filter((integration) => integration.name !== "BrowserSession"),
  sendClientReports: false,
});

document.getElementById("typeerror").addEventListener("click", () => {
  throw new TypeError("Synthetic browser type error");
});
document.getElementById("rejection").addEventListener("click", () => {
  Promise.reject(new Error("Synthetic browser rejection"));
});
document.getElementById("message").addEventListener("click", () => {
  Sentry.captureMessage("Synthetic browser message");
});
