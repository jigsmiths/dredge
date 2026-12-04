import { expect, test } from "vitest";
import { splitTitleArtist } from "./api";

test.each([
  ["Song by Artist", { title: "Song", artist: "Artist" }],
  ["Artist - Song", { title: "Song", artist: "Artist" }],
  ["Artist \u{2013} Song", { title: "Song", artist: "Artist" }],
  ["Just a title", { title: "Just a title", artist: "" }],
])("%s", (text, want) => {
  expect(splitTitleArtist(text)).toEqual(want);
});
