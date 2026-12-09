import { render, screen } from "@testing-library/svelte";
import userEvent from "@testing-library/user-event";
import { expect, test } from "vitest";
import type { Job } from "./api";
import CurrentJobs from "./CurrentJobs.svelte";

const job = (over: Partial<Job>): Job => ({
  id: 1,
  url: "https://open.spotify.com/playlist/abc",
  kind: "playlist",
  name: "Road trip",
  status: "running",
  created_at: "2026-12-01T10:00:00Z",
  total: 8,
  counts: { done: 2, downloading: 2, pending: 3, failed: 1 },
  ...over,
});

test("a running job lists its downloads in flight and its latest log line", () => {
  render(CurrentJobs, {
    props: {
      loaded: true,
      jobs: [
        job({
          activity: {
            downloading: [
              { pos: 1, title: "Barracuda", artists: ["Heart"], status: "downloading", bytes_done: 50, bytes_total: 200 },
              { pos: 2, title: "Uprising", artists: ["Muse"], status: "downloading" },
            ],
            recent: [
              { seq: 1, at: "2026-12-01T10:00:01Z", msg: "started" },
              { seq: 2, at: "2026-12-01T10:00:02Z", title: "Uprising", msg: "catalogue unavailable (HTTP 502), retrying in 3s", problem: true },
            ],
          },
        }),
      ],
    },
  });

  expect(screen.getByText("3 of 8 done, 2 downloading")).toBeTruthy();
  expect(screen.getByText("1 not fetched")).toBeTruthy();
  const bar = screen.getByRole("progressbar", { name: "Downloading Barracuda" });
  expect(bar.getAttribute("aria-valuenow")).toBe("50");
  expect(screen.getByText("Uprising").closest("[data-track]")?.textContent).toContain("starting");
  const last = screen.getByText("Uprising: catalogue unavailable (HTTP 502), retrying in 3s");
  expect(last.classList.contains("error")).toBe(true);
});

const queued = (id: number, name: string) => job({ id, name, status: "queued", total: 0, counts: {} });

test("a queued job says how many jobs are ahead of it", async () => {
  render(CurrentJobs, {
    props: { loaded: true, jobs: [queued(3, "Third"), job({ id: 1 }), job({ id: 2 })] },
  });
  await userEvent.click(screen.getByRole("radio", { name: /Queued/ }));
  expect(screen.getByText("waits for 2 jobs ahead of it")).toBeTruthy();
});

test("only the jobs in progress show by default", () => {
  render(CurrentJobs, {
    props: { loaded: true, jobs: [queued(3, "Waiting"), job({ id: 1, name: "Working" })] },
  });
  expect(screen.getByText("Working")).toBeTruthy();
  expect(screen.queryByText("Waiting")).toBeNull();
  expect(screen.getByRole("radio", { name: "In progress (1)" })).toBeTruthy();
  expect(screen.getByRole("radio", { name: "Queued (1)" })).toBeTruthy();
});

test("All lists running jobs first, then queued jobs with the next one on top", async () => {
  render(CurrentJobs, {
    props: {
      loaded: true,
      jobs: [queued(5, "Last"), queued(3, "Next"), job({ id: 4, name: "Running", status: "running" })],
    },
  });
  await userEvent.click(screen.getByRole("radio", { name: "All" }));
  const names = [...document.querySelectorAll(".job .name")].map((e) => e.textContent);
  expect(names).toEqual(["Running", "Next", "Last"]);
});

test("with nothing running it offers the queue", async () => {
  render(CurrentJobs, { props: { loaded: true, jobs: [queued(1, "Waiting"), queued(2, "Also waiting")] } });
  expect(screen.getByText(/Nothing running\./)).toBeTruthy();
  await userEvent.click(screen.getByRole("button", { name: "2 queued" }));
  expect(screen.getByText("Waiting")).toBeTruthy();
});
