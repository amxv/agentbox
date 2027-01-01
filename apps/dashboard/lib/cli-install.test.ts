import assert from "node:assert/strict";
import test from "node:test";
import { connectCommand } from "./cli-install";
import { cliSetupPrompt } from "./cli-login";

const board = "https://board.example";

test("one line installs the CLI from this board and signs in to it", () => {
  assert.equal(connectCommand(board, false), "curl -fsSL https://board.example/install.sh | sh && ~/.local/bin/agentbox login --base-url https://board.example");
  assert.equal(connectCommand(board, true), "irm https://board.example/install.ps1 | iex; agentbox login --base-url https://board.example");
});

test("a coding agent gets the command for either system", () => {
  const prompt = cliSetupPrompt(board);
  assert.ok(prompt.includes("curl -fsSL https://board.example/install.sh | sh\n"));
  assert.ok(prompt.includes("irm https://board.example/install.ps1 | iex\n"));
});
