import { render, screen, waitFor, within } from "@testing-library/svelte";
import userEvent from "@testing-library/user-event";
import { beforeEach, expect, test, vi } from "vitest";
import type { RecStatus } from "./api";
import App from "./App.svelte";
import { fakeApi, recConfig, recStatus, reset } from "./test/fake";

vi.mock("./api", async (orig) => ({
  ...(await orig<typeof import("./api")>()),
  api: (await import("./test/fake")).fakeApi,
}));

beforeEach(() => {
  reset();
  location.hash = "#/recs";
});

async function openForm() {
  const user = userEvent.setup();
  render(App);
  await user.click(await screen.findByRole("button", { name: "Add a listener" }));
  await screen.findByRole("dialog", { name: "Add a listener" });
  return user;
}

test("adding a listener sends the labelled fields and the checked playlists, then closes", async () => {
  fakeApi.saveRecUser.mockResolvedValue({});
  const user = await openForm();

  await user.type(screen.getByRole("textbox", { name: "Navidrome username" }), "alex");
  await user.type(screen.getByLabelText("Navidrome password"), "secret");
  await user.type(screen.getByRole("textbox", { name: "ListenBrainz username" }), "alexlb");

  const discovery = screen.getByRole("checkbox", { name: "Weekly Discovery" });
  const daily = screen.getByRole("checkbox", { name: "Daily Discovery" });
  expect(discovery.getAttribute("aria-checked")).toBe("true");
  daily.focus();
  await user.keyboard(" ");
  expect(daily.getAttribute("aria-checked")).toBe("true");
  discovery.focus();
  await user.keyboard(" ");
  expect(discovery.getAttribute("aria-checked")).toBe("false");

  await user.click(screen.getByRole("button", { name: "Save" }));
  await waitFor(() =>
    expect(fakeApi.saveRecUser).toHaveBeenCalledWith(
      { navidrome_user: "alex", navidrome_password: "secret", listenbrainz_user: "alexlb", follow: ["daily-discovery"] },
      undefined,
    ),
  );
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
});

test("the form says where each playlist's tracks come from", async () => {
  await openForm();
  expect(screen.getByText(/dredge makes Weekly Discovery itself/)).toBeTruthy();
  expect(screen.getByText(/Release Radar takes one song from each new release/)).toBeTruthy();
});

test("a new listener needs a password", async () => {
  const user = await openForm();
  await user.type(screen.getByRole("textbox", { name: "Navidrome username" }), "alex");
  await user.type(screen.getByRole("textbox", { name: "ListenBrainz username" }), "alexlb");
  await user.click(screen.getByRole("button", { name: "Save" }));
  expect(fakeApi.saveRecUser).not.toHaveBeenCalled();
});

test("a refused login keeps the form open and says why", async () => {
  fakeApi.saveRecUser.mockRejectedValue(new Error("Navidrome refused the login"));
  const user = await openForm();
  await user.type(screen.getByRole("textbox", { name: "Navidrome username" }), "alex");
  await user.type(screen.getByLabelText("Navidrome password"), "wrong");
  await user.type(screen.getByRole("textbox", { name: "ListenBrainz username" }), "alexlb");
  await user.click(screen.getByRole("button", { name: "Save" }));

  const dialog = screen.getByRole("dialog", { name: "Add a listener" });
  expect(await within(dialog).findByText("Navidrome refused the login")).toBeTruthy();
  expect(screen.getByRole("textbox", { name: "Navidrome username" })).toHaveProperty("value", "alex");
});

test("editing a listener starts from what is stored and needs no password", async () => {
  fakeApi.saveRecUser.mockResolvedValue({});
  const user = userEvent.setup();
  render(App);

  await user.click(await screen.findByRole("button", { name: "Edit sam" }));
  await screen.findByRole("dialog", { name: "Change sam" });
  expect(screen.getByRole("textbox", { name: "ListenBrainz username" })).toHaveProperty("value", "samlb");
  await user.click(screen.getByRole("button", { name: "Save" }));

  await waitFor(() =>
    expect(fakeApi.saveRecUser).toHaveBeenCalledWith(
      { navidrome_user: "sam", navidrome_password: "", listenbrainz_user: "samlb", follow: ["weekly-discovery"] },
      3,
    ),
  );
});

const withStatus = (over: Partial<RecStatus>) =>
  fakeApi.recStatus.mockImplementation(async () => ({ ...recStatus(), ...over }));

test("a listener's playlists show under their name, and one can be rebuilt", async () => {
  const user = userEvent.setup();
  fakeApi.recRebuild.mockResolvedValue(undefined);
  withStatus({
    users: [
      {
        ...recConfig().users[0],
        playlists: [
          { type: "weekly-discovery", playlist: "dredge:mix/4", name: "Mix", synced: 1, total: 2, found_at: "2026-12-07T00:00:00Z" },
        ],
      },
    ],
  });
  render(App);

  const sam = (await screen.findByRole("heading", { name: "sam" })).closest("section")!;
  expect(await within(sam).findByText(/1 of 2 tracks in Navidrome/)).toBeTruthy();
  await user.click(within(sam).getByRole("button", { name: "Rebuild Weekly Discovery for sam" }));
  await waitFor(() => expect(fakeApi.recRebuild).toHaveBeenCalledWith(3, "weekly-discovery"));
  expect(await screen.findByText(/A new mix is being picked/)).toBeTruthy();
});

test("a followed playlist that does not exist yet is listed without a rebuild button", async () => {
  render(App);
  const sam = (await screen.findByRole("heading", { name: "sam" })).closest("section")!;
  expect(within(sam).getByText("Weekly Discovery")).toBeTruthy();
  expect(within(sam).getByText("Not made yet")).toBeTruthy();
  expect(within(sam).queryByRole("button", { name: /Rebuild/ })).toBeNull();
});

test("tracks that leave soon show their title, folder and days left", async () => {
  const inDays = (d: number) => new Date(Date.now() + d * 86_400_000).toISOString();
  withStatus({
    due: [
      { path: "Singles/Heart/Barracuda.flac", unlisted_at: inDays(-13), expires_at: inDays(1) },
      { path: "Singles/Muse/Uprising.flac", unlisted_at: inDays(-11), expires_at: inDays(3) },
      { path: "Singles/Toto/Africa.flac", unlisted_at: inDays(-20), expires_at: inDays(-1) },
    ],
  });
  render(App);

  expect(await screen.findByRole("heading", { name: "Leaving soon" })).toBeTruthy();
  const row = (title: string) => screen.getByText(title).closest(".row")!.textContent!;
  expect(row("Barracuda")).toContain("Singles/Heart");
  expect(row("Barracuda")).toContain("tomorrow");
  expect(row("Uprising")).toContain("in 3 days");
  expect(row("Africa")).toContain("at the next check");
});

test("a dry run says nothing is removed", async () => {
  withStatus({
    dry_run: true,
    due: [{ path: "Singles/Heart/Barracuda.flac", unlisted_at: "2026-12-01T00:00:00Z", expires_at: "2026-12-15T00:00:00Z" }],
  });
  render(App);
  expect(await screen.findByText(/Dry run is on, so dredge removes nothing/)).toBeTruthy();
});

test("removing a listener asks first", async () => {
  const user = userEvent.setup();
  fakeApi.removeRecUser.mockResolvedValue(undefined);
  render(App);

  const remove = await screen.findByRole("button", { name: "Remove sam" });
  await user.click(remove);
  let dialog = await screen.findByRole("alertdialog", { name: "Remove sam?" });
  await user.click(within(dialog).getByRole("button", { name: "Cancel" }));
  await waitFor(() => expect(screen.queryByRole("alertdialog")).toBeNull());
  expect(fakeApi.removeRecUser).not.toHaveBeenCalled();

  await user.click(remove);
  dialog = await screen.findByRole("alertdialog", { name: "Remove sam?" });
  await user.click(within(dialog).getByRole("button", { name: "Remove" }));
  await waitFor(() => expect(fakeApi.removeRecUser).toHaveBeenCalledWith(3));
});
