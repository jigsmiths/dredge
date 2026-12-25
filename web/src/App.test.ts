import { render, screen, waitFor, within } from "@testing-library/svelte";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, test, vi } from "vitest";
import { Unauthorized } from "./api";
import App from "./App.svelte";
import { fakeApi, reset } from "./test/fake";

vi.mock("./api", async (orig) => ({
  ...(await orig<typeof import("./api")>()),
  api: (await import("./test/fake")).fakeApi,
}));

beforeEach(() => {
  reset();
  location.hash = "";
});

async function search(text: string) {
  const user = userEvent.setup();
  render(App);
  await user.type(await screen.findByRole("textbox", { name: "Song or link" }), text);
  await user.click(screen.getByRole("button", { name: "Search" }));
  return user;
}

describe("search", () => {
  test("shows a pending button and a named loading bar while it runs", async () => {
    let done!: (v: unknown) => void;
    fakeApi.search.mockReturnValue(new Promise((r) => (done = r)));
    await search("Song by Artist");

    expect(screen.getByRole("button", { name: "Searching…" })).toHaveProperty("disabled", false);
    expect(screen.getByRole("button", { name: "Searching…" }).getAttribute("aria-disabled")).toBe("true");
    expect(screen.getByRole("progressbar", { name: 'Searching for "Song by Artist"' })).toBeTruthy();

    done([]);
    await screen.findByRole("button", { name: "Search" });
    expect(screen.queryByRole("progressbar", { name: /Searching/ })).toBeNull();
  });

  test("searches lyrics when Lyrics is pressed and names the song each hit came from", async () => {
    fakeApi.search.mockResolvedValue([
      { isrc: "USSM10009075", title: "Barracuda", artists: ["Heart"], duration_ms: 261933, lyric_match: "Heart - Barracuda" },
    ]);
    const user = userEvent.setup();
    render(App);
    await user.click(await screen.findByRole("button", { name: "Lyrics" }));
    await user.type(screen.getByRole("textbox", { name: "Lyrics" }), "you lying so low");
    await user.click(screen.getByRole("button", { name: "Search" }));

    expect(fakeApi.search).toHaveBeenCalledWith("you lying so low", "lyrics");
    expect(await screen.findByText("Lyrics of Heart - Barracuda")).toBeTruthy();
  });

  test("the wanted form has labelled Title and Artist fields filled from the query", async () => {
    fakeApi.search.mockResolvedValue([]);
    const user = await search("Song by Artist");

    const title = await screen.findByRole("textbox", { name: "Title" });
    const artist = screen.getByRole("textbox", { name: "Artist" });
    expect(title).toHaveProperty("value", "Song");
    expect(artist).toHaveProperty("value", "Artist");

    await user.clear(artist);
    await user.type(artist, "Someone Else");
    await user.click(screen.getByRole("button", { name: "Want this" }));
    expect(fakeApi.want).toHaveBeenCalledWith("Song", "Someone Else");
  });

  test("an empty Artist field does not submit", async () => {
    fakeApi.search.mockResolvedValue([]);
    const user = await search("Just a title");

    expect(await screen.findByRole("textbox", { name: "Artist" })).toHaveProperty("value", "");
    await user.click(screen.getByRole("button", { name: "Want this" }));
    expect(fakeApi.want).not.toHaveBeenCalled();
  });
});

describe("version link", () => {
  const serve = (version: string) =>
    vi.stubGlobal("fetch", vi.fn(async () => ({ json: async () => ({ version }) })));

  test.each([
    ["0.5.0", "https://github.com/jigsmiths/dredge/releases/tag/v0.5.0"],
    ["v0.5.0", "https://github.com/jigsmiths/dredge/releases/tag/v0.5.0"],
  ])("release %s links to its tag", async (version, href) => {
    serve(version);
    render(App);
    expect((await screen.findByText(version)).getAttribute("href")).toBe(href);
  });

  test.each(["dev", "v0.5.0-3-gabc123", "v0.5.0-dirty", "abc123"])("%s is not a link", async (version) => {
    serve(version);
    render(App);
    expect((await screen.findByText(version)).hasAttribute("href")).toBe(false);
  });
});

test("the Recommendations tab moves to its page", async () => {
  const user = userEvent.setup();
  render(App);

  const tab = await screen.findByRole("tab", { name: "Recommendations" });
  expect(screen.getByRole("tab", { name: "Downloads" }).getAttribute("aria-selected")).toBe("true");
  await user.click(tab);
  expect(location.hash).toBe("#/recs");
  expect(await screen.findByRole("heading", { name: "Users" })).toBeTruthy();
  expect(tab.getAttribute("aria-selected")).toBe("true");
});

describe("API key", () => {
  const refuse = () => fakeApi.list.mockRejectedValue(new Unauthorized("API key needed"));

  beforeEach(() => localStorage.clear());

  test("when the server refuses, only the key form is shown", async () => {
    refuse();
    render(App);

    expect(await screen.findByLabelText("API key")).toBeTruthy();
    expect(screen.queryByRole("textbox", { name: "Song or link" })).toBeNull();
    expect(screen.queryByRole("tab")).toBeNull();
  });

  test("nothing is shown until the first request answers", async () => {
    fakeApi.list.mockReturnValue(new Promise(() => {}));
    render(App);

    expect(screen.queryByLabelText("API key")).toBeNull();
    expect(screen.queryByRole("textbox", { name: "Song or link" })).toBeNull();
  });

  test("a saved key that is refused says so", async () => {
    localStorage.setItem("dredge-api-key", "old");
    refuse();
    render(App);

    expect(await screen.findByText("That key was not accepted.")).toBeTruthy();
  });

  test("a missing key is not called wrong", async () => {
    refuse();
    render(App);

    await screen.findByLabelText("API key");
    expect(screen.queryByText("That key was not accepted.")).toBeNull();
  });

  test("Change key opens the form, and saving goes back to the app", async () => {
    const user = userEvent.setup();
    render(App);

    await user.click(await screen.findByRole("button", { name: "Change key" }));
    await user.type(screen.getByLabelText("API key"), " new ");
    await user.click(screen.getByRole("button", { name: "Save" }));

    expect(localStorage.getItem("dredge-api-key")).toBe("new");
    expect(await screen.findByRole("textbox", { name: "Song or link" })).toBeTruthy();
  });
});

describe("removing a job from history", () => {
  beforeEach(() => {
    location.hash = "#/jobs/7";
  });

  test("Cancel keeps it and returns focus to the button", async () => {
    const user = userEvent.setup();
    render(App);

    const remove = await screen.findByRole("button", { name: "Remove from history" });
    await user.click(remove);
    const dialog = await screen.findByRole("alertdialog", { name: "Remove this job from history?" });
    await user.click(within(dialog).getByRole("button", { name: "Cancel" }));

    await waitFor(() => expect(screen.queryByRole("alertdialog")).toBeNull());
    expect(fakeApi.remove).not.toHaveBeenCalled();
    await waitFor(() => expect(document.activeElement).toBe(remove));
  });

  test("Remove deletes it and goes back to the list", async () => {
    const user = userEvent.setup();
    fakeApi.remove.mockResolvedValue(undefined);
    render(App);

    await user.click(await screen.findByRole("button", { name: "Remove from history" }));
    const dialog = await screen.findByRole("alertdialog", { name: "Remove this job from history?" });
    await user.click(within(dialog).getByRole("button", { name: "Remove" }));

    await waitFor(() => expect(fakeApi.remove).toHaveBeenCalledWith(7));
    expect(location.hash).toBe("#/");
  });
});

describe("Monochrome session handoff", () => {
  test("saves the session from the link and drops it from the address", async () => {
    fakeApi.saveSession.mockResolvedValue({ state: "valid", expires: "2026-12-15T08:53:39Z" });
    location.hash = "#/monochrome-session?s=1797324819.abc%2Bdef";
    render(App);

    await waitFor(() => expect(fakeApi.saveSession).toHaveBeenCalledWith("1797324819.abc+def"));
    expect(location.href).not.toContain("1797324819");
    expect(await screen.findByRole("textbox", { name: "Song or link" })).toBeTruthy();
  });

  test("waits for the API key before saving", async () => {
    localStorage.clear();
    const user = userEvent.setup();
    fakeApi.list.mockRejectedValueOnce(new Unauthorized("API key needed"));
    fakeApi.saveSession.mockResolvedValue({ state: "valid", expires: "2026-12-15T08:53:39Z" });
    location.hash = "#/monochrome-session?s=1797324819.abc";
    render(App);

    await user.type(await screen.findByLabelText("API key"), "k");
    expect(fakeApi.saveSession).not.toHaveBeenCalled();
    await user.click(screen.getByRole("button", { name: "Save" }));

    await waitFor(() => expect(fakeApi.saveSession).toHaveBeenCalledWith("1797324819.abc"));
  });
});
