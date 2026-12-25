import { render, screen } from "@testing-library/svelte";
import { expect, test } from "vitest";
import type { Track } from "./api";
import DepthProfile from "./DepthProfile.svelte";

const mb = 1 << 20;
const track = (pos: number, status: string, over: Partial<Track> = {}): Track => ({
  pos,
  title: `Track ${pos}`,
  artists: ["Heart"],
  status,
  ...over,
});
const columns = () => [...document.querySelectorAll<HTMLElement>("[data-column]")];

test("draws one column a track in playlist order, deeper for a larger file", () => {
  render(DepthProfile, {
    props: { tracks: [track(2, "done", { bytes: 20 * mb }), track(1, "done", { bytes: 40 * mb }), track(3, "pending")] },
  });

  expect(columns().map((c) => c.dataset.column)).toEqual(["fetched", "fetched", "pending"]);
  expect(columns()[0].style.height).toBe("100%");
  expect(columns()[1].style.height).toBe("50%");
  expect(columns()[0].title).toBe("1. Track 1, Heart: 40.0 MB");
});

test("a download is as deep as its file will be and fills as it arrives", () => {
  render(DepthProfile, {
    props: { tracks: [track(1, "done", { bytes: 40 * mb }), track(2, "downloading", { bytes_done: 5 * mb, bytes_total: 20 * mb })] },
  });

  const [, loading] = columns();
  expect(loading.dataset.column).toBe("downloading");
  expect(loading.style.height).toBe("50%");
  expect((loading.firstElementChild as HTMLElement).style.height).toBe("25%");
});

test("tells apart what the library had, what arrived later and what is missing", () => {
  render(DepthProfile, {
    props: {
      tracks: [
        track(1, "have"),
        track(2, "done", { bytes: 0 }),
        track(3, "failed", { found_later: true }),
        track(4, "no_match"),
        track(5, "ambiguous"),
      ],
    },
  });

  expect(columns().map((c) => c.dataset.column)).toEqual(["owned", "owned", "owned", "missing", "missing"]);
  expect(
    screen.getByRole("img", { name: "5 tracks in playlist order: 3 already in the library, 2 not fetched" }),
  ).toBeTruthy();
});

test("names the first and last track of a longer job", () => {
  render(DepthProfile, { props: { tracks: Array.from({ length: 50 }, (_, i) => track(i + 1, "pending")) } });
  expect(screen.getByText("Track 1")).toBeTruthy();
  expect(screen.getByText("Track 50")).toBeTruthy();
});
