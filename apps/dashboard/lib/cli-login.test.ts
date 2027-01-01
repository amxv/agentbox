import assert from "node:assert/strict";
import test from "node:test";
import { cliCallback } from "./cli-login";

test("the answer goes back to the waiting command", () => {
  assert.equal(cliCallback("http://127.0.0.1:58036/callback", { code: "a b", state: "s" }), "http://127.0.0.1:58036/callback?code=a+b&state=s");
  assert.equal(cliCallback("http://localhost:3456/callback", { error: "Denied." }), "http://localhost:3456/callback?error=Denied.");
});

test("a link can't send the browser anywhere else", () => {
  for (const address of [
    "",
    "not an address",
    "javascript://127.0.0.1:1/callback%0aalert(1)",
    "javascript:alert(document.domain)",
    "data:text/html,hi",
    "https://127.0.0.1:3456/callback",
    "http://evil.example:3456/callback",
    "http://127.0.0.1.evil.example:3456/callback",
    "http://localhost@evil.example:3456/callback",
    "http://user:pass@127.0.0.1:3456/callback",
    "http://127.0.0.1/callback",
    "http://127.0.0.1:3456/elsewhere"
  ]) {
    assert.equal(cliCallback(address, { code: "secret" }), null, address);
  }
});
