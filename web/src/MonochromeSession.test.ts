import { render, screen, waitFor } from "@testing-library/svelte";
import userEvent from "@testing-library/user-event";
import { beforeEach, expect, test, vi } from "vitest";
import { Unauthorized, type SessionStatus } from "./api";
import MonochromeSession from "./MonochromeSession.svelte";
import { withoutClipboard } from "./test/clipboard";
import { fakeApi, reset } from "./test/fake";

vi.mock("./api", async (orig) => ({
  ...(await orig<typeof import("./api")>()),
  api: (await import("./test/fake")).fakeApi,
}));

const hours = (h: number) => new Date(Date.now() + h * 3_600_000).toISOString();
const valid: SessionStatus = { state: "valid", expires: hours(9) };

beforeEach(() => {
  reset();
  localStorage.clear();
});

const show = (props: Partial<{ status: SessionStatus; open: boolean; handoff: string; onhandled: () => void; onfail: (e: unknown) => void }> = {}) =>
  render(MonochromeSession, { props: { status: { state: "none" }, onfail: vi.fn(), ...props } });

test("an expired session asks to be renewed and says where downloads come from", async () => {
  const user = userEvent.setup();
  show({ status: { state: "expired", expires: hours(-3) } });

  expect(screen.getByText("The Monochrome session expired 3 h ago.")).toBeTruthy();
  expect(screen.getByText(/come from Soulseek until you renew it/)).toBeTruthy();
  await user.click(screen.getByRole("button", { name: "Renew session" }));
  expect(await screen.findByRole("dialog", { name: "Renew the Monochrome session" })).toBeTruthy();
});

test("names a refused session", () => {
  show({ status: { state: "rejected", expires: hours(2) } });
  expect(screen.getByText("Monochrome refused the session.")).toBeTruthy();
});

test.each([valid, { state: "none" } as SessionStatus])("$state asks for nothing", (status) => {
  show({ status });
  expect(screen.queryByRole("button", { name: "Renew session" })).toBeNull();
});

test("saves a pasted session and closes the dialog", async () => {
  const user = userEvent.setup();
  fakeApi.saveSession.mockResolvedValue(valid);
  show({ open: true });

  await user.click(await screen.findByText("Paste a session by hand"));
  await user.type(screen.getByLabelText("Monochrome session"), "1797324819.abc");
  await user.click(screen.getByRole("button", { name: "Save session" }));

  expect(fakeApi.saveSession).toHaveBeenCalledWith("1797324819.abc");
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
});

test("shows why a pasted session was not accepted and stays open", async () => {
  const user = userEvent.setup();
  fakeApi.saveSession.mockRejectedValue(new Error("invalid: monochrome: not a playback session"));
  show({ open: true });

  await user.click(await screen.findByText("Paste a session by hand"));
  await user.type(screen.getByLabelText("Monochrome session"), "nope");
  await user.click(screen.getByRole("button", { name: "Save session" }));

  expect(await screen.findByText("invalid: monochrome: not a playback session")).toBeTruthy();
  expect(screen.getByRole("dialog")).toBeTruthy();
});

test("saves a session handed over by the bookmarklet, once", async () => {
  const onhandled = vi.fn();
  fakeApi.saveSession.mockResolvedValue(valid);
  show({ handoff: "1797324819.abc", onhandled });

  await waitFor(() => expect(onhandled).toHaveBeenCalled());
  expect(fakeApi.saveSession).toHaveBeenCalledTimes(1);
  expect(fakeApi.saveSession).toHaveBeenCalledWith("1797324819.abc");
});

test("shows why a handed over session was not accepted", async () => {
  fakeApi.saveSession.mockRejectedValue(new Error("invalid: the session lapsed"));
  show({ handoff: "1.abc" });
  expect(await screen.findByText("invalid: the session lapsed")).toBeTruthy();
});

test("keeps a handed over session while the API key is missing", async () => {
  const onhandled = vi.fn();
  const onfail = vi.fn();
  fakeApi.saveSession.mockRejectedValue(new Unauthorized("API key needed"));
  show({ handoff: "1797324819.abc", onhandled, onfail });

  await waitFor(() => expect(onfail).toHaveBeenCalled());
  expect(onhandled).not.toHaveBeenCalled();
});

const setup = () => screen.findByText("Set up the bookmark in this browser");

test("the bookmark setup is open until this browser has used the bookmark", async () => {
  fakeApi.saveSession.mockResolvedValue(valid);
  const onhandled = vi.fn();
  const first = show({ open: true });
  expect((await setup()).closest("details")!.open).toBe(true);
  first.unmount();

  const handing = show({ handoff: "1797324819.abc", onhandled });
  await waitFor(() => expect(onhandled).toHaveBeenCalled());
  handing.unmount();

  show({ open: true });
  expect((await setup()).closest("details")!.open).toBe(false);
});

async function copyBookmarklet(): Promise<string> {
  const user = userEvent.setup();
  const writeText = vi.spyOn(navigator.clipboard, "writeText");
  show({ open: true });
  await user.click(await screen.findByRole("button", { name: "Copy it instead" }));
  return writeText.mock.calls[0][0];
}

test("copies a bookmarklet that hands the session to this dredge", async () => {
  const copied = await copyBookmarklet();

  expect(copied.startsWith("javascript:")).toBe(true);
  expect(copied).toContain(`${location.origin}${location.pathname}#/monochrome-session?s=`);
  expect(copied).toContain("playback-session");
  expect(await screen.findByText(/Bookmark copied\. .*type javascript: by hand/)).toBeTruthy();
});

test("shows the bookmarklet to copy by hand where the browser has no clipboard", async () => {
  const user = userEvent.setup();
  withoutClipboard();
  show({ open: true });

  await user.click(await screen.findByRole("button", { name: "Copy it instead" }));

  const box = (await screen.findByRole("textbox", { name: "Bookmark address" })) as HTMLInputElement;
  expect(box.value).toBe(screen.getByRole("link", { name: "Send session to dredge" }).getAttribute("href"));
  expect(box.readOnly).toBe(true);
});

test("offers the bookmarklet as a link to drag to the bookmarks bar, which does nothing when clicked", async () => {
  const copied = await copyBookmarklet();

  const link = screen.getByRole("link", { name: "Send session to dredge" });
  expect(link.getAttribute("href")).toBe(copied);
  const click = new MouseEvent("click", { bubbles: true, cancelable: true });
  link.dispatchEvent(click);
  expect(click.defaultPrevented).toBe(true);
});

test("the drag link never starts a text selection, so any drag picks it up", async () => {
  show({ open: true });
  const link = await screen.findByRole("link", { name: "Send session to dredge" });

  const select = new Event("selectstart", { bubbles: true, cancelable: true });
  link.firstChild!.dispatchEvent(select);

  expect(select.defaultPrevented).toBe(true);
  expect(link.getAttribute("draggable")).toBe("true");
});

const copiedBookmarklet = async () =>
  new Function((await copyBookmarklet()).slice("javascript:".length)) as () => void;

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
});

test("the bookmarklet hands nothing over when its prompt is cancelled", async () => {
  const run = await copiedBookmarklet();
  localStorage.setItem("playback-session", JSON.stringify({ session: "1797324819.abc", expires: 1797324819 }));
  vi.spyOn(window, "prompt").mockReturnValue(null);
  location.hash = "";

  run();

  expect(location.hash).toBe("");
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
