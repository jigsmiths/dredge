<script lang="ts">
  import { ago, count, jobLabel, type Job } from "./api";

  let { jobs, loaded }: { jobs: Job[]; loaded: boolean } = $props();

  const problems = (j: Job) =>
    count(j, "failed") +
    count(j, "not_stocked") +
    count(j, "lossy_only") +
    count(j, "no_match") +
    count(j, "ambiguous");
</script>

<h2>History</h2>
{#each jobs as j (j.id)}
  <a class="row job" href={`#/jobs/${j.id}`}>
    <span class="name">{jobLabel(j)}</span>
    <span class="chip {j.status}">{j.status}</span>
    <span class="muted">
      {count(j, "done")} downloaded, {count(j, "have")} already had{#if problems(j)}, {problems(j)} not fetched{/if}
      · {ago(j.finished_at ?? j.created_at)}
    </span>
  </a>
{:else}
  {#if loaded}<p class="muted">No finished jobs yet.</p>{/if}
{/each}

<style>
  .job {
    grid-template-columns: 1fr auto;
  }
  .job .muted {
    grid-column: 1 / -1;
  }
</style>
