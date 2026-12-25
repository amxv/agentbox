import assert from "node:assert/strict";
import test from "node:test";
import { shortRelativeTime } from "./relative-time";

const now = new Date(2026, 11, 25, 12, 0, 0).getTime();
const ago = (ms: number) => shortRelativeTime(new Date(now - ms).toISOString(), now, "en-US");
const minute = 60_000;
const hour = 60 * minute;
const day = 24 * hour;

test("recent times count up in the largest whole unit", () => {
  assert.equal(ago(59_999), "now");
  assert.equal(ago(minute), "1m");
  assert.equal(ago(hour - 1), "59m");
  assert.equal(ago(hour), "1h");
  assert.equal(ago(day - 1), "23h");
  assert.equal(ago(day), "1d");
  assert.equal(ago(7 * day - 1), "6d");
});

test("a time slightly in the future is now", () => {
  assert.equal(ago(-5_000), "now");
});

test("older times are dates, with the year only when it differs", () => {
  assert.equal(ago(7 * day), "Dec 18");
  assert.equal(ago(365 * day), "Dec 25, 2025");
});

test("an unreadable time shows nothing", () => {
  assert.equal(shortRelativeTime("soon", now), "");
});
