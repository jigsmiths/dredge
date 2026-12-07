import { render, screen, within } from "@testing-library/svelte";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import type { Job } from "./api";
import JobHistory from "./JobHistory.svelte";

const now = new Date(2026, 11, 7, 18, 0);

beforeEach(() => {
  vi.useFakeTimers({ toFake: ["Date"] });
  vi.setSystemTime(now);
});
afterEach(() => vi.useRealTimers());

const hoursAgo = (h: number) => new Date(now.getTime() - h * 3_600_000).toISOString();

const job = (id: number, over: Partial<Job> = {}): Job => ({
  id,
  url: `https://open.spotify.com/track/${id}`,
  kind: "track",
  name: `Job ${id}`,
  status: "done",
  created_at: hoursAgo(id),
  finished_at: hoursAgo(id),
  total: 1,
  counts: { done: 1 },
  ...over,
});

const names = () => screen.queryAllByRole("link").map((a) => a.querySelector(".name")?.textContent);

test("shows the ten newest jobs and ten more each time older ones are asked for", async () => {
  const user = userEvent.setup();
  render(JobHistory, { props: { loaded: true, jobs: Array.from({ length: 25 }, (_, i) => job(i + 1)) } });

  expect(names()).toHaveLength(10);
  expect(names()[0]).toBe("Job 1");

  await user.click(screen.getByRole("button", { name: "Show older" }));
  expect(names()).toHaveLength(20);

  await user.click(screen.getByRole("button", { name: "Show older" }));
  expect(names()).toHaveLength(25);
  expect(screen.queryByRole("button", { name: "Show older" })).toBeNull();
});

test("filters by who asked for the job and starts again from the newest", async () => {
  const user = userEvent.setup();
  const jobs = Array.from({ length: 15 }, (_, i) => job(i + 1));
  jobs[0].origin = "recommendation";
  jobs[3].origin = "recommendation";
  render(JobHistory, { props: { loaded: true, jobs } });

  await user.click(screen.getByRole("button", { name: "Show older" }));
  expect(names()).toHaveLength(15);

  await user.click(screen.getByRole("radio", { name: "Recommended" }));
  expect(names()).toEqual(["Job 1", "Job 4"]);

  await user.click(screen.getByRole("radio", { name: "Requested" }));
  expect(names()).toHaveLength(10);
  expect(names()).not.toContain("Job 1");
  expect(names()).not.toContain("Job 4");
});

test("groups jobs under the day they finished", () => {
  render(JobHistory, { props: { loaded: true, jobs: [job(1), job(2), job(20), job(70)] } });

  const today = screen.getByRole("heading", { name: "Today" }).closest("section")!;
  expect(within(today).getAllByRole("link")).toHaveLength(2);
  const yesterday = screen.getByRole("heading", { name: "Yesterday" }).closest("section")!;
  expect(within(yesterday).getByText("Job 20")).toBeTruthy();
  const older = new Date(hoursAgo(70)).toLocaleDateString(undefined, { day: "numeric", month: "short" });
  expect(screen.getByRole("heading", { name: older })).toBeTruthy();
});

test("says when a filter has no jobs", async () => {
  const user = userEvent.setup();
  render(JobHistory, { props: { loaded: true, jobs: [job(1)] } });

  await user.click(screen.getByRole("radio", { name: "Recommended" }));
  expect(screen.getByText("No finished recommendation jobs yet.")).toBeTruthy();
});
