<script lang="ts">
  import { jobLabel, type Job } from "./api";
  import { Button } from "@ui-sdk/svelte/button";

  let { jobs }: { jobs: Job[] } = $props();

  const firstPage = 5;
  const pageSize = 20;

  let shown = $state(firstPage);
  const queued = $derived(jobs.filter((j) => j.status === "queued").sort((a, b) => a.id - b.id));
</script>

<h2>Up next{#if queued.length}{" "}({queued.length}){/if}</h2>
{#each queued.slice(0, shown) as j (j.id)}
  <a class="row" href={`#/jobs/${j.id}`}><span class="name">{jobLabel(j)}</span></a>
{:else}
  <p class="muted">Nothing queued.</p>
{/each}
{#if queued.length > shown}
  <Button onclick={() => (shown += pageSize)}>Show more</Button>
{/if}
