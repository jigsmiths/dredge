<script lang="ts">
  import { api, active, size, type JobDetail, type Track } from "./api";
  import { confirm } from "@ui-sdk/svelte/alert-dialog";
  import { Button } from "@ui-sdk/svelte/button";
  import { Progress, ProgressIndicator, ProgressTrack, ProgressValue } from "@ui-sdk/svelte/progress";
  import Loading from "./Loading.svelte";

  let { id }: { id: number } = $props();

  let job = $state<JobDetail | null>(null);
  let error = $state("");

  async function load() {
    try {
      job = await api.get(id);
      error = "";
    } catch (e) {
      error = (e as Error).message;
    }
  }

  $effect(() => {
    load();
    const t = setInterval(load, 2000);
    return () => clearInterval(t);
  });

  async function act(f: (id: number) => Promise<unknown>) {
    try {
      await f(id);
      await load();
    } catch (e) {
      error = (e as Error).message;
    }
  }

  async function remove() {
    const yes = await confirm({
      title: "Remove this job from history?",
      description: "Downloaded files stay in the library.",
      confirmLabel: "Remove",
    });
    if (!yes) return;
    try {
      await api.remove(id);
      location.hash = "#/";
    } catch (e) {
      error = (e as Error).message;
    }
  }

  let copied = $state(false);
  async function copyLink() {
    try {
      await navigator.clipboard.writeText(job?.url ?? "");
      copied = true;
      setTimeout(() => (copied = false), 1500);
    } catch {
      error = "Could not copy the link";
    }
  }

  const by = (ts: Track[], ...st: string[]) => ts.filter((t) => st.includes(t.status));
  const who = (t: Track) => t.artists.join(", ");
  const why: Record<string, string> = {
    no_match: "no match",
    ambiguous: "ambiguous",
    not_stocked: "not on Monochrome",
    lossy_only: "only lossy on Monochrome",
    failed: "failed",
  };
</script>

<p class="back"><a href="#/">&larr; All jobs</a></p>

{#if job}
  <h1>{job.name || job.url}</h1>
  <p class="muted">
    {job.kind} · <span class="chip {job.status}">{job.status}</span>
    {#if job.total}· {job.total} tracks{/if}
  </p>
  {#if job.error}<p class="error">{job.error}</p>{/if}

  <div class="actions">
    {#if active(job)}
      <Button onclick={() => act(api.cancel)}>Cancel</Button>
    {:else}
      <Button data-variant="solid" onclick={() => act(api.retry)}>Retry</Button>
    {/if}
    {#if job.url.startsWith("http")}
      <Button onclick={copyLink}>{copied ? "Copied" : "Copy link"}</Button>
    {/if}
    {#if !active(job)}
      <Button data-variant="destructive" onclick={remove}>Remove from history</Button>
    {/if}
  </div>

  {@const now = by(job.tracks, "downloading")}
  {@const next = by(job.tracks, "pending")}
  {@const bad = by(job.tracks, "failed", "not_stocked", "lossy_only", "no_match", "ambiguous")}
  {@const ok = by(job.tracks, "done", "have", "duplicate")}

  {#if job.status === "resolving"}
    <Loading label="Looking up the tracks and checking the library" />
  {/if}

  {#if now.length}
    <h2>Downloading ({now.length})</h2>
    {#each now as t (t.pos)}
      <div class="t">
        <span>{t.title}</span>
        <span class="muted">{who(t)}</span>
        <span class="bar">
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
          {:else if t.bytes_done}
            <span class="muted">{size(t.bytes_done)}</span>
          {/if}
        </span>
      </div>
    {/each}
  {/if}

  {#if next.length}
    <h2>Still to do ({next.length})</h2>
    {#each next as t (t.pos)}
      <div class="t"><span>{t.title}</span><span class="muted">{who(t)}</span></div>
    {/each}
  {/if}

  {#if bad.length}
    <h2>Not fetched ({bad.length})</h2>
    {#each bad as t (t.pos)}
      <div class="t">
        <span>{t.title}</span>
        <span class="muted">{who(t)}</span>
        <span class="error">{why[t.status]}{t.reason ? `: ${t.reason}` : ""}</span>
      </div>
    {/each}
  {/if}

  {#if ok.length}
    <h2>Passed ({ok.length})</h2>
    {#each ok as t (t.pos)}
      <div class="t">
        <span>{t.title}</span>
        <span class="muted">{who(t)}</span>
        <span class="muted">
          {t.status === "done" ? `downloaded, ${size(t.bytes)}` : t.status === "have" ? "already had" : "repeat"}
        </span>
      </div>
    {/each}
  {/if}
{:else if error}
  <p class="error">{error}</p>
{:else}
  <Loading label="Loading job" />
{/if}

<style>
  .back {
    margin-top: 1.2rem;
  }
  h1 {
    margin-top: 0.5rem;
    font-size: 1.5rem;
  }
  .actions {
    margin: 1rem 0;
  }
  .t {
    display: grid;
    grid-template-columns: 2fr 1.5fr 1.5fr;
    gap: 0.6rem;
    align-items: center;
    padding: 0.4rem 0;
    border-bottom: 1px solid var(--ui-border);
    font-size: 0.92rem;
  }
  .t > span {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  @media (max-width: 600px) {
    .t {
      grid-template-columns: 1fr 1fr;
      gap: 0.1rem 0.6rem;
    }
    .t > span {
      white-space: normal;
      overflow-wrap: anywhere;
    }
    .t > span:first-child {
      grid-column: 1 / -1;
    }
  }
  .bar :global([data-slot="progress"]) {
    display: flex;
    align-items: center;
    gap: 0.5rem;
  }
  .bar :global([data-slot="progress-track"]) {
    flex: 1;
  }
</style>
