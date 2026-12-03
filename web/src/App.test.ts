import { render, screen, waitFor, within } from "@testing-library/svelte";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, test, vi } from "vitest";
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
  await user.type(screen.getByRole("textbox", { name: "Song or link" }), text);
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

  const tab = screen.getByRole("tab", { name: "Recommendations" });
  expect(screen.getByRole("tab", { name: "Downloads" }).getAttribute("aria-selected")).toBe("true");
  await user.click(tab);
  expect(location.hash).toBe("#/recs");
  expect(await screen.findByRole("heading", { name: "Users" })).toBeTruthy();
  expect(tab.getAttribute("aria-selected")).toBe("true");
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
