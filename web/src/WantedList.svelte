<script lang="ts">
  import { ago, api, type Wanted } from "./api";
  import { Button } from "@ui-sdk/svelte/button";
  import { Field, FieldLabel } from "@ui-sdk/svelte/field";
  import { Input } from "@ui-sdk/svelte/input";

  let {
    wanted,
    query = "",
    onchange,
    onfail,
  }: { wanted: Wanted[]; query?: string; onchange: () => Promise<void>; onfail: (e: unknown) => void } = $props();

  const pageSize = 10;

  let checking = $state(false);
  let shown = $state(pageSize);
  let filter = $state("");

  const fold = (s: string) => s.normalize("NFD").replace(/\p{M}/gu, "").toLowerCase();
  const matching = $derived.by(() => {
    const f = fold(filter.trim());
    return f ? wanted.filter((w) => fold(`${w.title} ${w.artists.join(" ")}`).includes(f)) : wanted;
  });

  $effect(() => {
    filter = query;
  });

  function refilter() {
    shown = pageSize;
  }

  async function checkNow() {
    checking = true;
    try {
      await api.checkWanted();
      setTimeout(() => (checking = false), 5000);
    } catch (e) {
      checking = false;
      onfail(e);
    }
  }

  async function checkTrack(w: Wanted) {
    try {
      await api.checkWantedTrack(w.id);
      await new Promise((done) => setTimeout(done, 5000));
    } catch (e) {
      onfail(e);
    }
  }

  async function unwant(w: Wanted) {
    try {
      await api.unwant(w.id);
      await onchange();
    } catch (e) {
      onfail(e);
    }
  }
</script>

{#if !wanted.length}
  <h1>Wanted</h1>
  <p class="muted">Nothing wanted. Tracks dredge could not find land here, and it keeps looking for them.</p>
{:else}
  <div class="heading">
    <h1>Wanted ({wanted.length})</h1>
    <Button onclick={checkNow} disabled={checking}>
      {#if checking}<span class="spinner" aria-hidden="true"></span>Checking{:else}Check now{/if}
    </Button>
  </div>
  <p class="muted lead">Not in the catalogue yet. Looked for again regularly and downloaded when found.</p>
  <div class="filter">
    <Field>
      <FieldLabel>Filter</FieldLabel>
      <Input type="search" placeholder="Title or artist" bind:value={filter} oninput={refilter} autocomplete="off" />
    </Field>
    {#if filter.trim()}<span class="muted">{matching.length} of {wanted.length}</span>{/if}
  </div>
  {#each matching.slice(0, shown) as w (w.id)}
    <div class="row want">
      <span class="name">{w.title}</span>
      <span class="muted">{w.artists.join(", ")}{#if w.checked_at}, checked {ago(w.checked_at)}{/if}</span>
      <div class="actions">
        <Button aria-label="Check {w.title}" onclick={() => checkTrack(w)} pendingAnnouncement="Checking">
          <span class="spinner" data-show="pending" aria-hidden="true"></span>Check
        </Button>
        <Button onclick={() => unwant(w)} pendingAnnouncement="Removing">
          <span class="spinner" data-show="pending" aria-hidden="true"></span>Remove
        </Button>
      </div>
    </div>
  {:else}
    <p class="muted">Nothing wanted matches.</p>
  {/each}
  {#if matching.length > shown}
    <Button onclick={() => (shown += pageSize)}>Show more</Button>
  {/if}
{/if}

<style>
  .lead {
    margin-bottom: 1rem;
  }
  .filter {
    display: flex;
    gap: 0.8rem;
    align-items: end;
    margin-bottom: 1rem;
  }
  .filter > :global([data-slot="field"]) {
    flex: 1;
  }
  .want {
    grid-template-columns: 1.6fr 1.4fr auto;
  }
  @media (max-width: 600px) {
    .want {
      grid-template-columns: 1fr auto;
    }
    .want > span {
      grid-column: 1;
    }
    .want > .actions {
      grid-column: 2;
      grid-row: 1 / span 2;
    }
  }
</style>
