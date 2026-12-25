import assert from "node:assert/strict";
import test from "node:test";
import { firstNewPost } from "./new-posts";

const post = (id: string, created_by_user_id: string, posted_via?: "dashboard" | "raycast" | "api_key") => ({ id, created_by_user_id, posted_via });

test("what a person wrote themselves is not new to them, but what their agent wrote is", () => {
  const unseen = [post("1", "me", "raycast"), post("2", "me", "dashboard"), post("3", "me", "api_key"), post("4", "me", "raycast")];
  assert.equal(firstNewPost(unseen, "me")?.id, "3");
  assert.equal(firstNewPost(unseen, "teammate")?.id, "1");
  assert.equal(firstNewPost(unseen.slice(0, 2), "me"), undefined);
  assert.equal(firstNewPost([post("old", "me")], "me")?.id, "old");
});
