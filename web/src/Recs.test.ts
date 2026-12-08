import { render, screen, waitFor, within } from "@testing-library/svelte";
import userEvent from "@testing-library/user-event";
import { beforeEach, expect, test, vi } from "vitest";
import App from "./App.svelte";
import { fakeApi, reset } from "./test/fake";

vi.mock("./api", async (orig) => ({
  ...(await orig<typeof import("./api")>()),
  api: (await import("./test/fake")).fakeApi,
}));

beforeEach(() => {
  reset();
  location.hash = "#/recs";
});

test("adding a user sends the labelled fields and the checked playlists", async () => {
  const user = userEvent.setup();
  fakeApi.saveRecUser.mockResolvedValue({});
  render(App);

  await user.type(await screen.findByRole("textbox", { name: "Navidrome username" }), "alex");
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
});

test("weekly discovery is followed from the start and says where its tracks come from", async () => {
  render(App);
  const discovery = await screen.findByRole("checkbox", { name: "Weekly Discovery" });
  expect(discovery.getAttribute("aria-checked")).toBe("true");
  expect(screen.getByText(/dredge makes Weekly Discovery itself/)).toBeTruthy();
});

test("the form says what goes into a release radar", async () => {
  render(App);
  await screen.findByRole("checkbox", { name: "Weekly Discovery" });
  expect(screen.getByText(/Release Radar takes one song from each new release/)).toBeTruthy();
});

test("a new user needs a password", async () => {
  const user = userEvent.setup();
  render(App);

  await user.type(await screen.findByRole("textbox", { name: "Navidrome username" }), "alex");
  await user.type(screen.getByRole("textbox", { name: "ListenBrainz username" }), "alexlb");
  await user.click(screen.getByRole("button", { name: "Save" }));
  expect(fakeApi.saveRecUser).not.toHaveBeenCalled();
});

test("settings save the days, interval and dry run switch", async () => {
  const user = userEvent.setup();
  fakeApi.saveRecSettings.mockResolvedValue({});
  render(App);

  const days = await screen.findByRole("textbox", { name: "Days to keep" });
  expect(days).toHaveProperty("value", "14");
  await user.click(screen.getByRole("button", { name: "More days" }));

  const dry = screen.getByRole("switch", { name: "Dry run" });
  expect(dry.getAttribute("aria-checked")).toBe("false");
  dry.focus();
  await user.keyboard(" ");
  expect(dry.getAttribute("aria-checked")).toBe("true");

  await user.click(screen.getByRole("button", { name: "Save settings" }));
  await waitFor(() =>
    expect(fakeApi.saveRecSettings).toHaveBeenCalledWith({ grace_days: 15, dry_run: true, check_interval: "6h" }),
  );
});

test("settings save how often wanted tracks are looked for", async () => {
  const user = userEvent.setup();
  fakeApi.saveRecSettings.mockResolvedValue({});
  fakeApi.saveWantSettings.mockResolvedValue({});
  render(App);

  const every = await screen.findByRole("textbox", { name: "Look for wanted tracks every" });
  expect(every).toHaveProperty("value", "24h0m0s");
  await user.clear(every);
  await user.type(every, "6h");

  const scheduled = screen.getByRole("switch", { name: "Look for wanted tracks on a schedule" });
  expect(scheduled.getAttribute("aria-checked")).toBe("true");

  await user.click(screen.getByRole("button", { name: "Save settings" }));
  await waitFor(() =>
    expect(fakeApi.saveWantSettings).toHaveBeenCalledWith({ scheduled: true, check_interval: "6h" }),
  );

  scheduled.focus();
  await user.keyboard(" ");
  expect(every).toHaveProperty("disabled", true);
});

test("removing a user asks first", async () => {
  const user = userEvent.setup();
  fakeApi.removeRecUser.mockResolvedValue(undefined);
  render(App);

  const remove = await screen.findByRole("button", { name: "Remove" });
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
