<script lang="ts">
  import { ago, api, type Wanted } from "./api";
  import { Button } from "@ui-sdk/svelte/button";

  let {
    wanted,
    onchange,
    onfail,
  }: { wanted: Wanted[]; onchange: () => Promise<void>; onfail: (e: unknown) => void } = $props();

  const pageSize = 10;

  let checking = $state(false);
  let shown = $state(pageSize);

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
  {#each wanted.slice(0, shown) as w (w.id)}
    <div class="row want">
      <span class="name">{w.title}</span>
      <span class="muted">{w.artists.join(", ")}{#if w.checked_at}, checked {ago(w.checked_at)}{/if}</span>
      <Button onclick={() => unwant(w)} pendingAnnouncement="Removing">
        <span class="spinner" data-show="pending" aria-hidden="true"></span>Remove
      </Button>
    </div>
  {/each}
  {#if wanted.length > shown}
    <Button onclick={() => (shown += pageSize)}>Show more</Button>
  {/if}
{/if}

<style>
  .lead {
    margin-bottom: 1rem;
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
    .want > :global([data-slot="button"]) {
      grid-column: 2;
      grid-row: 1 / span 2;
    }
  }
</style>
