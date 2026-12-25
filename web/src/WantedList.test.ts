import { render, screen } from "@testing-library/svelte";
import userEvent from "@testing-library/user-event";
import { expect, test, vi } from "vitest";
import type { Wanted } from "./api";
import WantedList from "./WantedList.svelte";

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

test("has no show more button when everything fits on one page", () => {
  render(WantedList, { props: props(10) });

  expect(screen.queryByRole("button", { name: "Show more" })).toBeNull();
});
