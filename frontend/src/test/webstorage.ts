// Node 25+ ships a global `localStorage` getter that returns undefined unless
// --localstorage-file is given. It shadows jsdom's Storage (vitest only copies
// jsdom keys the global lacks), so every localStorage test crashes on Node 26.
// Put jsdom's back. Must be the FIRST setup file.
const dom = (globalThis as { jsdom?: { window: Window } }).jsdom;
if (dom && globalThis.localStorage === undefined) {
  Object.defineProperty(globalThis, "localStorage", {
    configurable: true,
    value: dom.window.localStorage,
  });
}
