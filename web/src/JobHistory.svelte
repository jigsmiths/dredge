<script lang="ts">
  import { Button } from "@ui-sdk/svelte/button";
  import {
    SegmentedControl,
    SegmentedControlIndicator,
    SegmentedControlItem,
  } from "@ui-sdk/svelte/segmented-control";
  import { count, jobLabel, type Job } from "./api";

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

  const problems = (j: Job) =>
    count(j, "failed") +
    count(j, "not_stocked") +
    count(j, "lossy_only") +
    count(j, "no_match") +
    count(j, "ambiguous");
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
          {count(j, "done")} downloaded, {count(j, "have")} already had{#if foundLater(j)}, {foundLater(j)} found later{/if}{#if missing(j) > 0}, {missing(j)} not fetched{/if}
          · {time(j)}
        </span>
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
    margin: 1.8rem 0 0.5rem;
  }
  .heading h2 {
    margin: 0;
  }
  h3 {
    font-size: 0.8rem;
    font-weight: 500;
    color: var(--ui-muted-foreground);
    margin: 1rem 0 0.4rem;
  }
  .job {
    grid-template-columns: 1fr auto;
  }
  .job .muted {
    grid-column: 1 / -1;
  }
</style>
