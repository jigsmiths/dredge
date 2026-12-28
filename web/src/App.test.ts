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
    fakeApi.searchLyrics.mockResolvedValue({
      hits: [{ isrc: "USSM10009075", title: "Barracuda", artists: ["Heart"], duration_ms: 261933, lyric_match: "Heart - Barracuda", status: "new" }],
      not_in_catalogue: [],
    });
    const user = userEvent.setup();
    render(App);
    await user.click(await screen.findByRole("button", { name: "Lyrics" }));
    await user.type(screen.getByRole("textbox", { name: "Lyrics" }), "you lying so low");
    await user.click(screen.getByRole("button", { name: "Search" }));

    expect(fakeApi.searchLyrics).toHaveBeenCalledWith("you lying so low");
    expect(await screen.findByText("Lyrics of Heart - Barracuda")).toBeTruthy();
  });

  test("results say what dredge already does with them and link to it", async () => {
    const hit = (isrc: string, title: string) => ({ isrc, title, artists: ["Heart"], duration_ms: 200000 });
    fakeApi.searchLyrics.mockResolvedValue({
      hits: [
        { ...hit("A1", "Owned"), status: "have" },
        { ...hit("A2", "Fetched"), status: "downloaded", job_id: 3 },
        { ...hit("A3", "Coming"), status: "downloading", job_id: 4 },
        { ...hit("A4", "Waiting"), status: "queued", job_id: 5 },
        { ...hit("A5", "Fresh"), status: "new" },
      ],
      not_in_catalogue: [{ title: "Nicole Kidman", artist: "ADÉLA", status: "wanted" }],
    });
    const user = userEvent.setup();
    render(App);
    await user.click(await screen.findByRole("button", { name: "Lyrics" }));
    await user.type(screen.getByRole("textbox", { name: "Lyrics" }), "every single night");
    await user.click(screen.getByRole("button", { name: "Search" }));

    expect(await screen.findByText("In your library")).toBeTruthy();
    expect(screen.getByRole("link", { name: "Downloaded, see job 3" }).getAttribute("href")).toBe("#/jobs/3");
    expect(screen.getByRole("link", { name: "Downloading, see job 4" }).getAttribute("href")).toBe("#/jobs/4");
    expect(screen.getByRole("link", { name: "Queued, see job 5" }).getAttribute("href")).toBe("#/jobs/5");
    expect(screen.getByRole("link", { name: "On the wanted list" }).getAttribute("href")).toBe("#/wanted?q=Nicole%20Kidman");
    expect(screen.getAllByRole("button", { name: "Download" })).toHaveLength(1);
    expect(screen.queryByRole("button", { name: /^Want ADÉLA/ })).toBeNull();
  });

  test("a lyric match the catalogue lacks can be wanted in one press", async () => {
    fakeApi.searchLyrics.mockResolvedValue({ hits: [], not_in_catalogue: [{ title: "Nicole Kidman", artist: "ADÉLA", status: "new" }] });
    fakeApi.want.mockResolvedValue(undefined);
    const user = userEvent.setup();
    render(App);
    await user.click(await screen.findByRole("button", { name: "Lyrics" }));
    await user.type(screen.getByRole("textbox", { name: "Lyrics" }), "every single night");
    await user.click(screen.getByRole("button", { name: "Search" }));

    expect(await screen.findByText("Not downloadable yet")).toBeTruthy();
    await user.click(screen.getByRole("button", { name: "Want ADÉLA - Nicole Kidman" }));
    expect(fakeApi.want).toHaveBeenCalledWith("Nicole Kidman", "ADÉLA");
    expect(await screen.findByText("On the wanted list")).toBeTruthy();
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
  beforeEach(() => {
    location.hash = "#/settings";
  });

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
  expect(await screen.findByRole("heading", { name: "Recommendations" })).toBeTruthy();
  expect(tab.getAttribute("aria-selected")).toBe("true");
});

describe("the Wanted tab", () => {
  const wanted = [{ id: 1, title: "Orbiter", artists: ["Noah Kahan"], added_at: "2026-12-01T10:00:00Z" }];

  test("counts the wanted tracks and lists them on their own page", async () => {
    fakeApi.wanted.mockResolvedValue(wanted);
    const user = userEvent.setup();
    render(App);

    const tab = await screen.findByRole("tab", { name: "Wanted 1" });
    expect(screen.queryByText("Orbiter")).toBeNull();
    await user.click(tab);
    expect(location.hash).toBe("#/wanted");
    expect(await screen.findByText("Orbiter")).toBeTruthy();
  });

  test("a link with a query opens the wanted page filtered to it", async () => {
    fakeApi.wanted.mockResolvedValue([
      ...wanted,
      { id: 9, title: "Nicole Kidman", artists: ["ADÉLA"], added_at: "2026-12-01T10:00:00Z" },
    ]);
    location.hash = "#/wanted?q=Nicole%20Kidman";
    render(App);

    expect(await screen.findByText("Nicole Kidman")).toBeTruthy();
    expect(screen.queryByText("Orbiter")).toBeNull();
    expect(screen.getByRole("searchbox", { name: "Filter" })).toHaveProperty("value", "Nicole Kidman");
  });

  test("shows why a track could not be removed", async () => {
    fakeApi.wanted.mockResolvedValue(wanted);
    fakeApi.unwant.mockRejectedValue(new Error("internal error"));
    location.hash = "#/wanted";
    const user = userEvent.setup();
    render(App);

    await user.click(await screen.findByRole("button", { name: "Remove" }));
    expect(await screen.findByText("internal error")).toBeTruthy();
  });
});

test("the Settings tab moves to its page", async () => {
  const user = userEvent.setup();
  render(App);

  await user.click(await screen.findByRole("tab", { name: "Settings" }));
  expect(location.hash).toBe("#/settings");
  expect(await screen.findByRole("heading", { name: "This browser" })).toBeTruthy();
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

  test("unlocking saves the trimmed key and opens the app", async () => {
    const user = userEvent.setup();
    fakeApi.list.mockRejectedValueOnce(new Unauthorized("API key needed"));
    render(App);

    await user.type(await screen.findByLabelText("API key"), " new ");
    await user.click(screen.getByRole("button", { name: "Unlock" }));

    expect(localStorage.getItem("dredge-api-key")).toBe("new");
    expect(await screen.findByRole("textbox", { name: "Song or link" })).toBeTruthy();
  });

  test("the form gives password managers a name to save the key under", async () => {
    refuse();
    render(App);

    const key = await screen.findByLabelText("API key");
    expect(key.getAttribute("autocomplete")).toBe("current-password");
    const name = key.closest("form")!.querySelector('input[autocomplete="username"]');
    expect(name).toHaveProperty("value", "dredge");
  });

  test("a link from another device unlocks this browser and leaves the address", async () => {
    location.hash = "#/key?k=a%2Bb%20c";
    fakeApi.list.mockImplementation(async () => {
      if (localStorage.getItem("dredge-api-key") !== "a+b c") throw new Unauthorized("API key needed");
      return [];
    });
    render(App);

    expect(await screen.findByRole("textbox", { name: "Song or link" })).toBeTruthy();
    expect(location.hash).toBe("#/");
  });

  test("a link opened while dredge is already open unlocks it too", async () => {
    fakeApi.list.mockRejectedValueOnce(new Unauthorized("API key needed"));
    render(App);
    await screen.findByLabelText("API key");

    location.hash = "#/key?k=fresh";
    expect(await screen.findByRole("textbox", { name: "Song or link" })).toBeTruthy();
    expect(localStorage.getItem("dredge-api-key")).toBe("fresh");
  });

  test("a broken link is ignored", async () => {
    localStorage.setItem("dredge-api-key", "kept");
    location.hash = "#/key?k=%E0%A4%A";
    render(App);

    expect(await screen.findByRole("textbox", { name: "Song or link" })).toBeTruthy();
    expect(localStorage.getItem("dredge-api-key")).toBe("kept");
  });
});

describe("the session in the header", () => {
  test("shows how long it lasts and opens the renewal", async () => {
    const expires = new Date(Date.now() + 9.5 * 3_600_000).toISOString();
    fakeApi.session.mockResolvedValue({ state: "valid", expires });
    const user = userEvent.setup();
    render(App);

    await user.click(await screen.findByRole("button", { name: "Monochrome: 9 h left" }));
    expect(await screen.findByRole("dialog", { name: "Renew the Monochrome session" })).toBeTruthy();
  });

  test("says when there is none", async () => {
    render(App);
    expect(await screen.findByRole("button", { name: "No Monochrome session" })).toBeTruthy();
  });

  test("notices an expiry without a reload", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      const expires = new Date(Date.now() + 60_000).toISOString();
      fakeApi.session.mockResolvedValueOnce({ state: "valid", expires });
      fakeApi.session.mockResolvedValue({ state: "expired", expires: new Date(Date.now() - 1000).toISOString() });
      render(App);
      await screen.findByRole("button", { name: /Monochrome: / });
      await vi.advanceTimersByTimeAsync(3100);
      expect(await screen.findByText(/The Monochrome session expired/)).toBeTruthy();
    } finally {
      vi.useRealTimers();
    }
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
    await user.click(screen.getByRole("button", { name: "Unlock" }));

    await waitFor(() => expect(fakeApi.saveSession).toHaveBeenCalledWith("1797324819.abc"));
  });
});
