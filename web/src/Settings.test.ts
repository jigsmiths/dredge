import { render, screen, waitFor } from "@testing-library/svelte";
import userEvent from "@testing-library/user-event";
import { beforeEach, expect, test, vi } from "vitest";
import App from "./App.svelte";
import { withoutClipboard } from "./test/clipboard";
import { fakeApi, reset } from "./test/fake";

vi.mock("./api", async (orig) => ({
  ...(await orig<typeof import("./api")>()),
  api: (await import("./test/fake")).fakeApi,
}));

beforeEach(() => {
  reset();
  localStorage.clear();
  location.hash = "#/settings";
  fakeApi.saveRecSettings.mockResolvedValue({});
  fakeApi.saveWantSettings.mockResolvedValue({});
});

const every = () => screen.findByRole("combobox", { name: "Look for wanted tracks" });

test("saves the days, interval and dry run switch", async () => {
  const user = userEvent.setup();
  render(App);

  const days = await screen.findByRole("textbox", { name: "Days to keep" });
  expect(days).toHaveProperty("value", "14");
  await user.click(screen.getByRole("button", { name: "More days" }));

  const dry = screen.getByRole("switch", { name: "Dry run" });
  expect(dry.getAttribute("aria-checked")).toBe("false");
  dry.focus();
  await user.keyboard(" ");

  await user.selectOptions(screen.getByRole("combobox", { name: "Check ListenBrainz" }), "Every 12 hours");
  await user.click(screen.getByRole("button", { name: "Save settings" }));

  await waitFor(() =>
    expect(fakeApi.saveRecSettings).toHaveBeenCalledWith({ grace_days: 15, dry_run: true, check_interval: "720m" }),
  );
  expect(await screen.findByText("Settings saved.")).toBeTruthy();
});

test("shows stored intervals in words and saves a new one", async () => {
  const user = userEvent.setup();
  render(App);

  expect(await every()).toHaveProperty("value", "1440");
  await user.selectOptions(await every(), "Every 6 hours");
  await user.click(screen.getByRole("button", { name: "Save settings" }));

  await waitFor(() =>
    expect(fakeApi.saveWantSettings).toHaveBeenCalledWith({ scheduled: true, check_interval: "360m" }),
  );
});

test("an interval set outside the page stays selectable", async () => {
  fakeApi.wantSettings.mockResolvedValue({ scheduled: true, check_interval: "1h30m0s" });
  render(App);

  const select = (await every()) as HTMLSelectElement;
  expect(select.selectedOptions[0].textContent).toBe("Every 90 minutes");
});

test("Only when I ask switches the schedule off and keeps its interval", async () => {
  const user = userEvent.setup();
  render(App);

  await user.selectOptions(await every(), "Only when I ask");
  await user.click(screen.getByRole("button", { name: "Save settings" }));

  await waitFor(() =>
    expect(fakeApi.saveWantSettings).toHaveBeenCalledWith({ scheduled: false, check_interval: "24h0m0s" }),
  );
});

test("a schedule that is off shows as Only when I ask", async () => {
  fakeApi.wantSettings.mockResolvedValue({ scheduled: false, check_interval: "24h0m0s" });
  render(App);

  const select = (await every()) as HTMLSelectElement;
  expect(select.selectedOptions[0].textContent).toBe("Only when I ask");
});

test("adding a device shows a code and copies a link that holds the key", async () => {
  localStorage.setItem("dredge-api-key", "a+b c");
  const user = userEvent.setup();
  const writeText = vi.spyOn(navigator.clipboard, "writeText");
  render(App);

  expect(screen.queryByRole("img", { name: /QR code/ })).toBeNull();
  await user.click(await screen.findByRole("button", { name: "Add a device" }));
  expect(screen.getByRole("img", { name: "QR code that unlocks dredge" })).toBeTruthy();
  expect(screen.getByText(/contains your API key/)).toBeTruthy();

  await user.click(screen.getByRole("button", { name: "Copy link" }));
  expect(writeText).toHaveBeenCalledWith(`${location.origin}${location.pathname}#/key?k=a%2Bb%20c`);
});

test("shows the device link to copy by hand where the browser has no clipboard", async () => {
  localStorage.setItem("dredge-api-key", "a+b c");
  const user = userEvent.setup();
  withoutClipboard();
  render(App);

  await user.click(await screen.findByRole("button", { name: "Add a device" }));
  expect(screen.queryByRole("textbox", { name: "Link for the other device" })).toBeNull();
  await user.click(screen.getByRole("button", { name: "Copy link" }));

  const box = (await screen.findByRole("textbox", { name: "Link for the other device" })) as HTMLInputElement;
  expect(box.value).toBe(`${location.origin}${location.pathname}#/key?k=a%2Bb%20c`);
  expect(box.readOnly).toBe(true);
  await user.click(box);
  expect(box.value.slice(box.selectionStart!, box.selectionEnd!)).toBe(box.value);
});

test("forgetting the key removes it from this browser", async () => {
  localStorage.setItem("dredge-api-key", "k");
  const user = userEvent.setup();
  render(App);

  await user.click(await screen.findByRole("button", { name: "Forget the key here" }));
  expect(localStorage.getItem("dredge-api-key")).toBeNull();
  expect(await screen.findByText(/Anyone who can reach dredge can use it/)).toBeTruthy();
  expect(screen.queryByRole("button", { name: "Add a device" })).toBeNull();
});

test("without a key there is nothing to share or forget", async () => {
  render(App);
  await every();
  expect(screen.queryByRole("button", { name: "Add a device" })).toBeNull();
  expect(screen.getByText(/Anyone who can reach dredge can use it/)).toBeTruthy();
});

test("removes the Monochrome session", async () => {
  const expires = new Date(Date.now() + 9 * 3_600_000).toISOString();
  fakeApi.session.mockResolvedValueOnce({ state: "valid", expires }).mockResolvedValue({ state: "none" });
  const user = userEvent.setup();
  render(App);

  await user.click(await screen.findByRole("button", { name: "Remove session" }));
  expect(fakeApi.clearSession).toHaveBeenCalled();
  expect(await screen.findByText("There is no session. Downloads come from Soulseek.")).toBeTruthy();
});

test("a failed save is shown", async () => {
  const user = userEvent.setup();
  fakeApi.saveRecSettings.mockRejectedValue(new Error("internal error"));
  render(App);

  await every();
  await user.click(screen.getByRole("button", { name: "Save settings" }));
  expect(await screen.findByText("internal error")).toBeTruthy();
  expect(screen.queryByText("Settings saved.")).toBeNull();
});
