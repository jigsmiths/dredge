<script lang="ts">
  import { Button } from "@ui-sdk/svelte/button";
  import {
    SegmentedControl,
    SegmentedControlIndicator,
    SegmentedControlItem,
  } from "@ui-sdk/svelte/segmented-control";
  import { count, jobLabel, problems, type Job } from "./api";

  let { jobs, loaded }: { jobs: Job[]; loaded: boolean } = $props();

  const pageSize = 10;
  const empty: Record<string, string> = {
    all: "No finished jobs yet.",
    requested: "No finished requested jobs yet.",
    recommended: "No finished recommendation jobs yet.",
  };

  let filter = $state<string | null>("all");
  let shown = $state(pageSize);

  const recommended = (j: Job) => j.origin === "recommendation";
  const filtered = $derived(
    filter === "all" ? jobs : jobs.filter((j) => recommended(j) === (filter === "recommended")),
  );
  const days = $derived(byDay(filtered.slice(0, shown)));

  const foundLater = (j: Job) => j.found_later ?? 0;
  const missing = (j: Job) => problems(j) - foundLater(j);

  const finished = (j: Job) => new Date(j.finished_at ?? j.created_at);

  function dayLabel(d: Date): string {
    const today = new Date();
    const yesterday = new Date(today);
    yesterday.setDate(today.getDate() - 1);
    if (d.toDateString() === today.toDateString()) return "Today";
    if (d.toDateString() === yesterday.toDateString()) return "Yesterday";
    const year = d.getFullYear() === today.getFullYear() ? undefined : "numeric";
    return d.toLocaleDateString(undefined, { day: "numeric", month: "short", year });
  }

  function byDay(list: Job[]): { label: string; jobs: Job[] }[] {
    const groups = new Map<string, Job[]>();
    for (const j of list) {
      const label = dayLabel(finished(j));
      groups.set(label, [...(groups.get(label) ?? []), j]);
    }
    return [...groups].map(([label, jobs]) => ({ label, jobs }));
  }

  const time = (j: Job) => finished(j).toLocaleTimeString(undefined, { hour: "2-digit", minute: "2-digit" });
</script>

<div class="heading">
  <h2>History</h2>
  {#if jobs.length}
    <SegmentedControl aria-label="Show jobs" bind:value={filter} onValueChange={() => (shown = pageSize)}>
      <SegmentedControlIndicator />
      <SegmentedControlItem value="all">All</SegmentedControlItem>
      <SegmentedControlItem value="requested">Requested</SegmentedControlItem>
      <SegmentedControlItem value="recommended">Recommended</SegmentedControlItem>
    </SegmentedControl>
  {/if}
</div>

{#each days as day (day.label)}
  <section>
    <h3>{day.label}</h3>
    {#each day.jobs as j (j.id)}
      <a class="row job" href={`#/jobs/${j.id}`}>
        <span class="name">{jobLabel(j)}</span>
        <span class="chip {j.status}">{j.status}</span>
        <span class="muted">
          {count(j, "done")} downloaded, {count(j, "have")} already had{#if foundLater(j)}, {foundLater(j)} found later{/if}{#if missing(j) > 0}, <span class="error">{missing(j)} not fetched</span>{/if}
          · {time(j)}
        </span>
        {#if j.total}
          <span class="strip" aria-hidden="true">
            <i class="fetched" style:flex-grow={count(j, "done")}></i>
            <i class="owned" style:flex-grow={count(j, "have") + count(j, "duplicate") + foundLater(j)}></i>
            <i class="missing" style:flex-grow={Math.max(0, missing(j))}></i>
          </span>
        {/if}
      </a>
    {/each}
  </section>
{:else}
  {#if loaded}<p class="muted">{empty[filter ?? "all"]}</p>{/if}
{/each}

{#if filtered.length > shown}
  <Button onclick={() => (shown += pageSize)}>Show older</Button>
{/if}

<style>
  .heading {
    margin: 2.25rem 0 0.5rem;
  }
  .heading h2 {
    margin: 0;
  }
  h3 {
    font-size: 0.9rem;
    font-weight: 550;
    color: var(--ui-muted-foreground);
    margin: 1.1rem 0 0.4rem;
  }
  .job {
    grid-template-columns: 1fr auto;
  }
  .job > .muted,
  .strip {
    grid-column: 1 / -1;
  }
  .strip {
    display: flex;
    height: 0.5rem;
    max-width: 26rem;
    margin-top: 0.2rem;
  }
  .strip i {
    flex-basis: 0;
  }
  .fetched {
    background: var(--deep);
  }
  .owned {
    background: var(--land);
  }
  .missing {
    box-shadow: inset 0 0 0 2px var(--ui-destructive);
  }
</style>
