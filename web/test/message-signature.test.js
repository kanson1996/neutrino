import test from "node:test";
import assert from "node:assert/strict";

import { messageSignature } from "../src/message-signature.js";

function message(id, text, extraBlocks = []) {
  return { id, role: "assistant", blocks: [{ type: "text", text }, ...extraBlocks] };
}

test("empty transcript has a stable signature", () => {
  assert.equal(messageSignature([]), messageSignature(null));
  assert.equal(messageSignature(undefined), "0");
});

test("streaming text growth changes the signature", () => {
  const before = [message("m1", "hello")];
  const after = [message("m1", "hello world")];
  assert.notEqual(messageSignature(before), messageSignature(after));
});

test("same-length text replacement changes the signature", () => {
  const before = [message("m1", "abc")];
  const after = [message("m1", "abd")];
  assert.notEqual(messageSignature(before), messageSignature(after));
});

test("identical messages keep the same signature", () => {
  const messages = [message("m1", "hello"), message("m2", "world")];
  assert.equal(messageSignature(messages), messageSignature(structuredClone(messages)));
});

test("new messages and blocks change the signature", () => {
  const one = [message("m1", "hello")];
  const two = [message("m1", "hello"), message("m2", "again")];
  const extraBlock = [message("m1", "hello", [{ type: "tool_use", name: "Bash", input: {} }])];
  assert.notEqual(messageSignature(one), messageSignature(two));
  assert.notEqual(messageSignature(one), messageSignature(extraBlock));
});

test("tool result content growth changes the signature", () => {
  const before = [{ id: "u1", role: "user", blocks: [{ type: "tool_result", content: "ok" }] }];
  const after = [{ id: "u1", role: "user", blocks: [{ type: "tool_result", content: "ok, done" }] }];
  assert.notEqual(messageSignature(before), messageSignature(after));
});
