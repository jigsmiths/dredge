<script lang="ts">
  import { count, jobLabel, size, type Job } from "./api";
  import { Progress, ProgressIndicator, ProgressLabel, ProgressTrack, ProgressValue } from "@ui-sdk/svelte/progress";
  import Loading from "./Loading.svelte";

  let { jobs, loaded }: { jobs: Job[]; loaded: boolean } = $props();

  const finished = (j: Job) => j.total - count(j, "pending") - count(j, "downloading");
  const problems = (j: Job) =>
    count(j, "failed") + count(j, "not_stocked") + count(j, "lossy_only") + count(j, "no_match") + count(j, "ambiguous");
  const ahead = (j: Job) => jobs.filter((o) => o.id < j.id).length;
  const latest = (j: Job) => j.activity?.recent[j.activity.recent.length - 1];
</script>

<h2>Now</h2>
{#each jobs as j (j.id)}
  <a class="row job" href={`#/jobs/${j.id}`}>
    <span class="name">{jobLabel(j)}</span>
    <span class="chip {j.status}">{j.status}</span>
    {#if j.total}
      <Progress value={finished(j)} max={j.total}>
        <ProgressLabel class="muted"
          >{finished(j)} of {j.total} done{#if count(j, "downloading")}, {count(j, "downloading")} downloading{/if}</ProgressLabel
        >
        <ProgressTrack><ProgressIndicator /></ProgressTrack>
      </Progress>
      {#if problems(j)}<span class="error wide">{problems(j)} not fetched</span>{/if}
    {/if}
    {#if j.status === "queued"}
      <span class="muted wide">waits for {ahead(j)} job{ahead(j) === 1 ? "" : "s"} ahead of it</span>
    {:else if j.status === "resolving" && !j.activity?.downloading.length}
      <span class="muted wide">looking up tracks and checking the library</span>
    {/if}
    {#each j.activity?.downloading ?? [] as t (t.pos)}
      <span class="track wide" data-track>
        <span class="title">{t.title} <span class="muted">{t.artists.join(", ")}</span></span>
        {#if t.bytes_total}
          <Progress
            value={t.bytes_done ?? 0}
            max={t.bytes_total}
            format={{ style: "percent" }}
            aria-label={`Downloading ${t.title}`}
          >
            <ProgressTrack><ProgressIndicator /></ProgressTrack>
            <ProgressValue class="muted" />
          </Progress>
          <span class="muted">{size(t.bytes_total)}</span>
        {:else}
          <span class="muted">starting</span>
        {/if}
      </span>
    {/each}
    {#if latest(j)}
      {@const e = latest(j)!}
      <span class="last wide" class:error={e.problem} class:muted={!e.problem} title={e.msg}
        >{e.title ? `${e.title}: ` : ""}{e.msg}</span
      >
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
  .job > :global([data-slot="progress"]),
  .wide {
    grid-column: 1 / -1;
  }
  .track {
    display: grid;
    grid-template-columns: minmax(0, 1fr) 10rem 4.5rem;
    align-items: center;
    gap: 0.6rem;
    font-size: 0.85rem;
  }
  .track :global([data-slot="progress"]) {
    display: flex;
    align-items: center;
    gap: 0.5rem;
  }
  .track :global([data-slot="progress-track"]) {
    flex: 1;
  }
  .title,
  .last {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .last {
    font-size: 0.85rem;
  }
  @media (max-width: 600px) {
    .track {
      grid-template-columns: 1fr 1fr;
    }
    .track .title {
      grid-column: 1 / -1;
    }
  }
</style>
