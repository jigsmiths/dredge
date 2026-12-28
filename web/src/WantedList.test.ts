import { render, screen } from "@testing-library/svelte";
import userEvent from "@testing-library/user-event";
import { beforeEach, expect, test, vi } from "vitest";
import type { Wanted } from "./api";
import { fakeApi, reset } from "./test/fake";
import WantedList from "./WantedList.svelte";

vi.mock("./api", async (orig) => ({
  ...(await orig<typeof import("./api")>()),
  api: (await import("./test/fake")).fakeApi,
}));

beforeEach(reset);

const want = (id: number): Wanted => ({
  id,
  title: `Track ${id}`,
  artists: ["Artist"],
  added_at: "2026-12-01T10:00:00Z",
});

const props = (n: number) => ({
  wanted: Array.from({ length: n }, (_, i) => want(i + 1)),
  onchange: vi.fn(),
  onfail: vi.fn(),
});

const titles = () => document.querySelectorAll(".want .name");

test("shows how many tracks are wanted", () => {
  render(WantedList, { props: props(25) });

  expect(screen.getByRole("heading", { name: "Wanted (25)" })).toBeTruthy();
});

test("shows ten tracks and ten more each time more are asked for", async () => {
  const user = userEvent.setup();
  render(WantedList, { props: props(25) });

  expect(titles()).toHaveLength(10);
  expect(titles()[0].textContent).toBe("Track 1");

  await user.click(screen.getByRole("button", { name: "Show more" }));
  expect(titles()).toHaveLength(20);

  await user.click(screen.getByRole("button", { name: "Show more" }));
  expect(titles()).toHaveLength(25);
  expect(screen.queryByRole("button", { name: "Show more" })).toBeNull();
});

test("says what lands here when nothing is wanted", () => {
  render(WantedList, { props: props(0) });

  expect(screen.getByText(/Nothing wanted/)).toBeTruthy();
  expect(screen.queryByRole("button", { name: "Check now" })).toBeNull();
});

const mixed = () => ({
  wanted: [
    { ...want(1), title: "Nicole Kidman", artists: ["ADÉLA"] },
    { ...want(2), title: "Barracuda", artists: ["Heart"] },
    ...Array.from({ length: 12 }, (_, i) => ({ ...want(i + 3), title: `Heartbeat ${i}`, artists: ["Someone"] })),
  ],
  onchange: vi.fn(),
  onfail: vi.fn(),
});

test("filters by title or artist, ignoring case and accents", async () => {
  const user = userEvent.setup();
  render(WantedList, { props: mixed() });

  await user.type(screen.getByRole("searchbox", { name: "Filter" }), "adela");
  expect([...titles()].map((t) => t.textContent)).toEqual(["Nicole Kidman"]);
  expect(screen.getByText("1 of 14")).toBeTruthy();

  await user.clear(screen.getByRole("searchbox", { name: "Filter" }));
  await user.type(screen.getByRole("searchbox", { name: "Filter" }), "heart");
  expect(titles()).toHaveLength(10);
  expect(screen.getByRole("button", { name: "Show more" })).toBeTruthy();
});

test("starts filtered when given a query, and says when nothing matches", async () => {
  render(WantedList, { props: { ...mixed(), query: "Nicole Kidman" } });
  expect([...titles()].map((t) => t.textContent)).toEqual(["Nicole Kidman"]);

  const user = userEvent.setup();
  await user.type(screen.getByRole("searchbox", { name: "Filter" }), "zzz");
  expect(titles()).toHaveLength(0);
  expect(screen.getByText("Nothing wanted matches.")).toBeTruthy();
});

test("checks one track without checking the others", async () => {
  const user = userEvent.setup();
  render(WantedList, { props: props(3) });

  await user.click(screen.getByRole("button", { name: "Check Track 2" }));

  expect(fakeApi.checkWantedTrack.mock.calls).toEqual([[2]]);
  expect(fakeApi.checkWanted).not.toHaveBeenCalled();
});

test("says why a track could not be checked", async () => {
  const user = userEvent.setup();
  const p = props(1);
  const gone = new Error("wanted track not found");
  fakeApi.checkWantedTrack.mockRejectedValue(gone);
  render(WantedList, { props: p });

  await user.click(screen.getByRole("button", { name: "Check Track 1" }));

  expect(p.onfail).toHaveBeenCalledWith(gone);
});

test("has no show more button when everything fits on one page", () => {
  render(WantedList, { props: props(10) });

  expect(screen.queryByRole("button", { name: "Show more" })).toBeNull();
});
