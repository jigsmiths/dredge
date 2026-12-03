<script lang="ts">
  import { count, jobLabel, type Job } from "./api";
  import { Progress, ProgressIndicator, ProgressLabel, ProgressTrack } from "@ui-sdk/svelte/progress";
  import Loading from "./Loading.svelte";

  let { jobs, loaded }: { jobs: Job[]; loaded: boolean } = $props();

  const finished = (j: Job) => j.total - count(j, "pending") - count(j, "downloading");
</script>

<h2>Now</h2>
{#each jobs as j (j.id)}
  <a class="row job" href={`#/jobs/${j.id}`}>
    <span class="name">{jobLabel(j)}</span>
    <span class="chip {j.status}">{j.status}</span>
    {#if j.total}
      <Progress value={finished(j)} max={j.total}>
        <ProgressLabel class="muted">{finished(j)} of {j.total} tracks</ProgressLabel>
        <ProgressTrack><ProgressIndicator /></ProgressTrack>
      </Progress>
    {/if}
  </a>
{:else}
  {#if loaded}
    <p class="muted">Nothing running.</p>
  {:else}
    <Loading label="Loading jobs" />
  {/if}
{/each}

<style>
  .job {
    grid-template-columns: 1fr auto;
  }
  .job :global([data-slot="progress"]) {
    grid-column: 1 / -1;
  }
</style>
