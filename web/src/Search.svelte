<script lang="ts">
  import { api, clock, isLink, splitTitleArtist, type Hit, type SearchBy, type SearchStatus, type Song } from "./api";
  import { Button } from "@ui-sdk/svelte/button";
  import { Field, FieldDescription, FieldLabel, FieldLegend, FieldSet } from "@ui-sdk/svelte/field";
  import { Input } from "@ui-sdk/svelte/input";
  import { Toggle, ToggleGroup } from "@ui-sdk/svelte/toggle";
  import Loading from "./Loading.svelte";

  let {
    error = $bindable(),
    onchange,
    onfail,
  }: { error: string; onchange: () => Promise<void>; onfail: (e: unknown) => void } = $props();

  let link = $state("");
  let hits = $state<Hit[] | null>(null);
  let notInCatalogue = $state<Song[]>([]);
  let wantedSongs = $state<string[]>([]);
  const songKey = (s: Song) => `${s.artist} - ${s.title}`;
  let searched = $state("");
  let searching = $state("");
  let busy = $state(false);
  let wantTitle = $state("");
  let wantArtist = $state("");
  let wanting = $state(false);
  let by = $state<SearchBy[]>(["title"]);
  const byLyrics = $derived(by[0] === "lyrics");

  async function go(e: SubmitEvent) {
    e.preventDefault();
    const text = link.trim();
    searching = text;
    busy = true;
    try {
      if (isLink(text)) {
        const j = await api.submit(text);
        link = "";
        hits = null;
        error = "";
        await onchange();
        location.hash = `#/jobs/${j.id}`;
      } else {
        if (byLyrics) {
          ({ hits, not_in_catalogue: notInCatalogue } = await api.searchLyrics(text));
        } else {
          hits = await api.search(text);
          notInCatalogue = [];
        }
        wantedSongs = [];
        searched = text;
        error = "";
        ({ title: wantTitle, artist: wantArtist } = byLyrics ? { title: "", artist: "" } : splitTitleArtist(text));
      }
    } catch (e) {
      onfail(e);
    } finally {
      busy = false;
    }
  }

  const jobLabels = { downloaded: "Downloaded", downloading: "Downloading", queued: "Queued" };

  async function pick(h: Hit) {
    try {
      const j = await api.submitTrack(h);
      link = "";
      hits = null;
      error = "";
      await onchange();
      location.hash = `#/jobs/${j.id}`;
    } catch (e) {
      onfail(e);
    }
  }

  async function wantSong(s: Song) {
    try {
      await api.want(s.title, s.artist);
      wantedSongs = [...wantedSongs, songKey(s)];
      error = "";
      await onchange();
    } catch (e) {
      onfail(e);
    }
  }

  async function want(e: SubmitEvent) {
    e.preventDefault();
    wanting = true;
    try {
      await api.want(wantTitle, wantArtist);
      hits = null;
      link = "";
      error = "";
      await onchange();
    } catch (e) {
      onfail(e);
    } finally {
      wanting = false;
    }
  }
</script>

{#snippet known(s: SearchStatus, title: string)}
  {#if s.status === "have"}
    <span class="muted">In your library</span>
  {:else if s.status === "wanted"}
    <a href="#/wanted?q={encodeURIComponent(title)}">On the wanted list</a>
  {:else if "job_id" in s}
    <a href="#/jobs/{s.job_id}">{jobLabels[s.status]}, see job {s.job_id}</a>
  {/if}
{/snippet}

<div class="band">
  <form class="page search" onsubmit={go}>
    <Field>
      {#if byLyrics}
        <FieldLabel>Lyrics</FieldLabel>
        <Input placeholder="A line from the song" bind:value={link} required />
      {:else}
        <FieldLabel>Song or link</FieldLabel>
        <Input placeholder="Title and artist, or a Spotify or ListenBrainz link" bind:value={link} required />
      {/if}
    </Field>
    <Button type="submit" data-variant="solid" disabled={busy} focusableWhenDisabled>
      {#if busy}
        <span class="spinner" aria-hidden="true"></span>{isLink(searching) ? "Starting…" : "Searching…"}
      {:else}
        {isLink(link) ? "Download" : "Search"}
      {/if}
    </Button>
    <ToggleGroup bind:value={by} deselectable={false} aria-label="Search by">
      <Toggle value="title" data-variant="outline">Title</Toggle>
      <Toggle value="lyrics" data-variant="outline">Lyrics</Toggle>
    </ToggleGroup>
  </form>
</div>
<div class="page">
  {#if busy}
    <Loading label={isLink(searching) ? "Starting the download" : `Searching for "${searching}"`} />
  {/if}
  {#if error}<p class="error failed" role="alert">{error}</p>{/if}

  {#if hits}
    <h2>Results for "{searched}"</h2>
    {#each hits as h (h.isrc)}
      <div class="row hit">
        <span class="name">{h.title}</span>
        <span class="muted">
          {h.artists.join(", ")} · {clock(h.duration_ms)}
          {#if h.lyric_match}<br /><small>Lyrics of {h.lyric_match}</small>{/if}
        </span>
        {#if h.status === "new"}
          <Button onclick={() => pick(h)} pendingAnnouncement="Starting the download">
            <span class="spinner" data-show="pending" aria-hidden="true"></span>Download
          </Button>
        {:else}
          {@render known(h, h.title)}
        {/if}
      </div>
    {:else}
      <p class="muted">Nothing downloadable found.</p>
    {/each}
    {#each notInCatalogue as s (songKey(s))}
      <div class="row hit">
        <span class="name">{s.title}</span>
        <span class="muted">{s.artist} · <span>Not downloadable yet</span></span>
        {#if wantedSongs.includes(songKey(s))}
          {@render known({ status: "wanted" }, s.title)}
        {:else if s.status !== "new"}
          {@render known(s, s.title)}
        {:else}
          <Button onclick={() => wantSong(s)} aria-label="Want {songKey(s)}" pendingAnnouncement="Adding to the wanted list">
            <span class="spinner" data-show="pending" aria-hidden="true"></span>Want this
          </Button>
        {/if}
      </div>
    {/each}
    <form class="panel" onsubmit={want}>
      <FieldSet>
        <FieldLegend>Not here?</FieldLegend>
        <FieldDescription>Add it to the wanted list and dredge will keep looking.</FieldDescription>
        <div class="pair">
          <Field>
            <FieldLabel>Title</FieldLabel>
            <Input bind:value={wantTitle} required autocomplete="off" />
          </Field>
          <Field>
            <FieldLabel>Artist</FieldLabel>
            <Input bind:value={wantArtist} required autocomplete="off" />
          </Field>
        </div>
      </FieldSet>
      <div class="actions">
        <Button type="submit" data-variant="solid" disabled={wanting} focusableWhenDisabled>
          {#if wanting}
            <span class="spinner" aria-hidden="true"></span>Adding…
          {:else}
            Want this
          {/if}
        </Button>
      </div>
    </form>
  {/if}
</div>

<style>
  .search {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto;
    gap: 0.75rem 0.6rem;
    align-items: end;
    padding-block: 0.6rem 1.4rem;
  }
  .search :global([data-slot="input"]),
  .search > :global([data-slot="button"]) {
    height: 3.25rem;
    font-size: 1.1rem;
  }
  .search > :global([data-slot="button"]) {
    padding-inline: 1.25rem;
  }
  .failed {
    padding-block: 1rem;
  }
  .pair {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 0.8rem;
  }
  .hit {
    grid-template-columns: 1.6fr 1.4fr auto;
  }
  @media (max-width: 600px) {
    .pair {
      grid-template-columns: 1fr;
    }
    .hit {
      grid-template-columns: 1fr auto;
    }
    .hit > span {
      grid-column: 1;
    }
    .hit > :global([data-slot="button"]) {
      grid-column: 2;
      grid-row: 1 / span 2;
    }
  }
</style>
