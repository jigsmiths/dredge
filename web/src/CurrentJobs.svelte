<script lang="ts">
  import { api, count, jobLabel, problems, size, type Job, type Track } from "./api";
  import { Progress, ProgressIndicator, ProgressTrack, ProgressValue } from "@ui-sdk/svelte/progress";
  import DepthProfile from "./DepthProfile.svelte";
  import ProfileKey from "./ProfileKey.svelte";

  let { jobs, onfail }: { jobs: Job[]; onfail: (e: unknown) => void } = $props();

  const running = $derived(jobs.filter((j) => j.status !== "queued").sort((a, b) => a.id - b.id));
  const lead = $derived(running[0]?.id);

  let drawn = $state<{ id: number; tracks: Track[] } | null>(null);

  $effect(() => {
    if (lead === undefined) return;
    const id = lead;
    let lastSeq = 0;
    let stopped = false;
    async function load() {
      try {
        const job = await api.get(id, lastSeq);
        lastSeq = job.events[job.events.length - 1]?.seq ?? lastSeq;
        if (!stopped) drawn = { id, tracks: job.tracks };
      } catch (e) {
        if (!stopped) onfail(e);
      }
    }
    load();
    const timer = setInterval(load, 3000);
    return () => {
      stopped = true;
      clearInterval(timer);
    };
  });

  const profile = (j: Job) => (j.id === lead && drawn?.id === j.id ? drawn.tracks : []);
  const finished = (j: Job) => j.total - count(j, "pending") - count(j, "downloading");
  const latest = (j: Job) => j.activity?.recent[j.activity.recent.length - 1];
</script>

{#if running.length}
  <section class="now" aria-label="Running now">
    <div class="page">
      {#each running as j (j.id)}
        <div class="job" class:drawn={profile(j).length}>
          <DepthProfile tracks={profile(j)} />
          <div class="line">
            <p>
              <a class="name" href={`#/jobs/${j.id}`}>{jobLabel(j)}</a>
              {#if j.total}
                <span
                  >{finished(j)} of {j.total} done{#if count(j, "downloading")}, {count(j, "downloading")} downloading{/if}</span
                >
                {#if problems(j)}<strong class="error">{problems(j)} not fetched</strong>{/if}
              {/if}
            </p>
            {#if profile(j).length}<ProfileKey />{/if}
          </div>
          {#if j.status === "resolving" && !j.activity?.downloading.length}
            <p class="muted">Looking up tracks and checking the library</p>
          {/if}
          {#each j.activity?.downloading ?? [] as t (t.pos)}
            <p class="track" data-track>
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
            </p>
          {/each}
          {#if latest(j)}
            {@const e = latest(j)!}
            <p class="last" class:error={e.problem} class:muted={!e.problem} title={e.msg}
              >{e.title ? `${e.title}: ` : ""}{e.msg}</p
            >
          {/if}
        </div>
      {/each}
    </div>
  </section>
{/if}

<style>
  .now {
    border-top: 1.5px solid var(--ui-foreground);
    background: var(--ui-muted);
  }
  .job {
    display: grid;
    gap: 0.4rem;
    padding-bottom: 1rem;
  }
  .job + .job {
    border-top: 1px solid var(--ui-border);
  }
  .job:not(.drawn) {
    padding-top: 1rem;
  }
  .line {
    display: flex;
    flex-wrap: wrap;
    justify-content: space-between;
    gap: 0.3rem 1.5rem;
  }
  .name {
    font-weight: 650;
  }
  .track {
    display: grid;
    grid-template-columns: minmax(0, 1fr) 12rem 4.5rem;
    align-items: center;
    gap: 0.6rem;
  }
  .track :global([data-slot="progress"]) {
    display: flex;
    align-items: center;
    gap: 0.5rem;
  }
  .track :global([data-slot="progress-track"]) {
    flex: 1;
    background: var(--ui-background);
  }
  .title,
  .last {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  @media (max-width: 600px) {
    .track {
      grid-template-columns: minmax(0, 1fr) 4.5rem;
      row-gap: 0.1rem;
    }
    .track .title {
      grid-column: 1 / -1;
    }
  }
</style>
