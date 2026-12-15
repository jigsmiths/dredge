import { render, screen, waitFor } from "@testing-library/svelte";
import userEvent from "@testing-library/user-event";
import { beforeEach, expect, test, vi } from "vitest";
import MonochromeSession from "./MonochromeSession.svelte";
import { fakeApi, reset } from "./test/fake";

vi.mock("./api", async (orig) => ({
  ...(await orig<typeof import("./api")>()),
  api: (await import("./test/fake")).fakeApi,
}));

const expires = "2026-12-15T08:53:39Z";
const until = new Date(expires).toLocaleString();

beforeEach(reset);

test("says when there is no session and where downloads go instead", async () => {
  render(MonochromeSession, { props: { onfail: vi.fn() } });

  expect(await screen.findByText("No Monochrome session. Downloads go to Soulseek.")).toBeTruthy();
});

test("shows until when a session is valid", async () => {
  fakeApi.session.mockResolvedValue({ state: "valid", expires });
  render(MonochromeSession, { props: { onfail: vi.fn() } });

  expect(await screen.findByText(`Monochrome session valid until ${until}.`)).toBeTruthy();
});

test("names a refused session", async () => {
  fakeApi.session.mockResolvedValue({ state: "rejected", expires });
  render(MonochromeSession, { props: { onfail: vi.fn() } });

  expect(await screen.findByText("Monochrome refused the session. Downloads go to Soulseek.")).toBeTruthy();
});

test("saves a pasted session and shows the new status", async () => {
  const user = userEvent.setup();
  fakeApi.saveSession.mockResolvedValue({ state: "valid", expires });
  render(MonochromeSession, { props: { onfail: vi.fn() } });

  await user.click(await screen.findByRole("button", { name: "Paste session" }));
  await user.type(screen.getByLabelText("Monochrome session"), "1797324819.abc");
  await user.click(screen.getByRole("button", { name: "Save" }));

  expect(fakeApi.saveSession).toHaveBeenCalledWith("1797324819.abc");
  expect(await screen.findByText(`Monochrome session valid until ${until}.`)).toBeTruthy();
});

test("shows why a session was not accepted", async () => {
  const user = userEvent.setup();
  fakeApi.saveSession.mockRejectedValue(new Error("invalid: monochrome: not a playback session"));
  render(MonochromeSession, { props: { onfail: vi.fn() } });

  await user.click(await screen.findByRole("button", { name: "Paste session" }));
  await user.type(screen.getByLabelText("Monochrome session"), "nope");
  await user.click(screen.getByRole("button", { name: "Save" }));

  expect(await screen.findByText("invalid: monochrome: not a playback session")).toBeTruthy();
});

test("removes a session", async () => {
  const user = userEvent.setup();
  fakeApi.session.mockResolvedValueOnce({ state: "valid", expires }).mockResolvedValue({ state: "none" });
  render(MonochromeSession, { props: { onfail: vi.fn() } });

  await user.click(await screen.findByRole("button", { name: "Remove" }));

  expect(fakeApi.clearSession).toHaveBeenCalled();
  expect(await screen.findByText("No Monochrome session. Downloads go to Soulseek.")).toBeTruthy();
});

test("saves a session handed over by the bookmarklet, once", async () => {
  const onhandled = vi.fn();
  fakeApi.saveSession.mockResolvedValue({ state: "valid", expires });
  render(MonochromeSession, { props: { onfail: vi.fn(), handoff: "1797324819.abc", onhandled } });

  await waitFor(() => expect(onhandled).toHaveBeenCalled());
  expect(fakeApi.saveSession).toHaveBeenCalledTimes(1);
  expect(fakeApi.saveSession).toHaveBeenCalledWith("1797324819.abc");
});

test("copies a bookmarklet that hands the session to this dredge", async () => {
  const user = userEvent.setup();
  const writeText = vi.spyOn(navigator.clipboard, "writeText");
  render(MonochromeSession, { props: { onfail: vi.fn() } });

  await user.click(await screen.findByRole("button", { name: "Copy bookmarklet" }));

  const copied = writeText.mock.calls[0][0];
  expect(copied.startsWith("javascript:")).toBe(true);
  expect(copied).toContain(`${location.origin}${location.pathname}#/monochrome-session?s=`);
  expect(copied).toContain("playback-session");
  expect(await screen.findByText(/Bookmarklet copied\. .*type javascript: by hand/)).toBeTruthy();
});

test("offers the bookmarklet as a link to drag to the bookmarks bar, which does nothing when clicked", async () => {
  const user = userEvent.setup();
  const writeText = vi.spyOn(navigator.clipboard, "writeText");
  render(MonochromeSession, { props: { onfail: vi.fn() } });
  await user.click(await screen.findByRole("button", { name: "Copy bookmarklet" }));

  const link = screen.getByRole("link", { name: "Send session to dredge" });
  expect(link.getAttribute("href")).toBe(writeText.mock.calls[0][0]);
  const click = new MouseEvent("click", { bubbles: true, cancelable: true });
  link.dispatchEvent(click);
  expect(click.defaultPrevented).toBe(true);
});

test("the drag link never starts a text selection, so any drag picks it up", async () => {
  render(MonochromeSession, { props: { onfail: vi.fn() } });
  const link = await screen.findByRole("link", { name: "Send session to dredge" });

  const select = new Event("selectstart", { bubbles: true, cancelable: true });
  link.firstChild!.dispatchEvent(select);

  expect(select.defaultPrevented).toBe(true);
  expect(link.getAttribute("draggable")).toBe("true");
});

async function copiedBookmarklet(): Promise<() => void> {
  const user = userEvent.setup();
  const writeText = vi.spyOn(navigator.clipboard, "writeText");
  render(MonochromeSession, { props: { onfail: vi.fn() } });
  await user.click(await screen.findByRole("button", { name: "Copy bookmarklet" }));
  const copied: string = writeText.mock.calls[0][0];
  return new Function(copied.slice("javascript:".length)) as () => void;
}

test("the bookmarklet says so when monochrome.st has no session yet", async () => {
  const run = await copiedBookmarklet();
  const alert = vi.spyOn(window, "alert").mockImplementation(() => {});
  localStorage.removeItem("playback-session");

  run();

  expect(alert).toHaveBeenCalledWith(expect.stringContaining("Play a track"));
});

test("the bookmarklet shows the session it finds, then hands it over", async () => {
  const run = await copiedBookmarklet();
  localStorage.setItem("playback-session", JSON.stringify({ session: "1797324819.a b", expires: 1797324819 }));
  const prompt = vi.spyOn(window, "prompt").mockImplementation((_, shown) => shown ?? null);
  location.hash = "";

  run();

  expect(prompt).toHaveBeenCalledWith(expect.any(String), "1797324819.a b");
  expect(location.hash).toBe("#/monochrome-session?s=1797324819.a%20b");
  localStorage.removeItem("playback-session");
});

test("the bookmarklet hands nothing over when its prompt is cancelled", async () => {
  const run = await copiedBookmarklet();
  localStorage.setItem("playback-session", JSON.stringify({ session: "1797324819.abc", expires: 1797324819 }));
  vi.spyOn(window, "prompt").mockReturnValue(null);
  location.hash = "";

  run();

  expect(location.hash).toBe("");
  localStorage.removeItem("playback-session");
});

test("the bookmarklet drops the session for a new one when its prompt comes back empty", async () => {
  const run = await copiedBookmarklet();
  localStorage.setItem("playback-session", JSON.stringify({ session: "1797324819.abc", expires: 1797324819 }));
  vi.spyOn(window, "prompt").mockReturnValue("");
  const alert = vi.spyOn(window, "alert").mockImplementation(() => {});
  location.hash = "";

  run();

  expect(localStorage.getItem("playback-session")).toBeNull();
  expect(alert).toHaveBeenCalledWith(expect.stringContaining("click this bookmark again"));
  expect(location.hash).toBe("");
});
