<script lang="ts">
  import { api, clock, isLink, type Hit } from "./api";
  import { Button } from "@ui-sdk/svelte/button";
  import { Field, FieldDescription, FieldLabel, FieldLegend, FieldSet } from "@ui-sdk/svelte/field";
  import { Input } from "@ui-sdk/svelte/input";
  import Loading from "./Loading.svelte";

  let {
    error = $bindable(),
    onchange,
    onfail,
  }: { error: string; onchange: () => Promise<void>; onfail: (e: unknown) => void } = $props();

  let link = $state("");
  let hits = $state<Hit[] | null>(null);
  let searched = $state("");
  let searching = $state("");
  let busy = $state(false);
  let wantTitle = $state("");
  let wantArtist = $state("");
  let wanting = $state(false);

  // A link starts a download; anything else searches, and the user picks.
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
        hits = await api.search(text);
        searched = text;
        error = "";
        // "song by artist" or "artist - song" splits into the two fields; otherwise the artist is left to fill in
        const by = text.match(/^(.+?)\s+by\s+(.+)$/i);
        const dash = text.match(/^(.+?)\s+[-\u{2013}]\s+(.+)$/u);
        [wantTitle, wantArtist] = by ? [by[1], by[2]] : dash ? [dash[2], dash[1]] : [text, ""];
      }
    } catch (e) {
      onfail(e);
    } finally {
      busy = false;
    }
  }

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

<form class="search" onsubmit={go}>
  <Field>
    <FieldLabel>Song or link</FieldLabel>
    <Input placeholder="Title and artist, or a Spotify or ListenBrainz link" bind:value={link} required />
  </Field>
  <Button type="submit" data-variant="solid" disabled={busy} focusableWhenDisabled>
    {#if busy}
      <span class="spinner" aria-hidden="true"></span>{isLink(searching) ? "Starting…" : "Searching…"}
    {:else}
      {isLink(link) ? "Download" : "Search"}
    {/if}
  </Button>
</form>
{#if busy}
  <Loading label={isLink(searching) ? "Starting the download" : `Searching for "${searching}"`} />
{/if}
{#if error}<p class="error">{error}</p>{/if}

{#if hits}
  <h2>Results for "{searched}"</h2>
  {#each hits as h (h.isrc)}
    <div class="row hit">
      <span class="name">{h.title}</span>
      <span class="muted">{h.artists.join(", ")} · {clock(h.duration_ms)}</span>
      <Button onclick={() => pick(h)} pendingAnnouncement="Starting the download">
        <span class="spinner" data-show="pending" aria-hidden="true"></span>Download
      </Button>
    </div>
  {:else}
    <p class="muted">Nothing downloadable found.</p>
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

<style>
  .search {
    display: flex;
    gap: 0.5rem;
    align-items: end;
    margin: 1.2rem 0 1rem;
  }
  .search > :global([data-slot="field"]) {
    flex: 1;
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
