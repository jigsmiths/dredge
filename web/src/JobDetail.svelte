<script lang="ts">
  import { untrack } from "svelte";
  import { api, active, isProblem, size, type JobDetail, type LogEvent, type Track } from "./api";
  import { confirm } from "@ui-sdk/svelte/alert-dialog";
  import { Button } from "@ui-sdk/svelte/button";
  import { Progress, ProgressIndicator, ProgressTrack, ProgressValue } from "@ui-sdk/svelte/progress";
  import {
    ScrollArea,
    ScrollAreaContent,
    ScrollAreaScrollbar,
    ScrollAreaThumb,
    ScrollAreaViewport,
  } from "@ui-sdk/svelte/scroll-area";
  import DepthProfile from "./DepthProfile.svelte";
  import Loading from "./Loading.svelte";
  import ProfileKey from "./ProfileKey.svelte";

  let { id }: { id: number } = $props();

  let job = $state<JobDetail | null>(null);
  let error = $state("");
  let log = $state<LogEvent[]>([]);

  async function load() {
    const asked = id;
    try {
      const last = log.length ? log[log.length - 1].seq : 0;
      const next = await api.get(asked, last);
      if (asked !== id) return;
      log = [...log, ...next.events];
      job = next;
      error = "";
    } catch (e) {
      error = (e as Error).message;
    }
  }

  $effect(() => {
    id;
    untrack(() => {
      log = [];
      job = null;
      load();
    });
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

  const at = (iso: string) => new Date(iso).toLocaleTimeString([], { hour12: false });
  const when = (iso: string) => new Date(iso).toLocaleString();
  const elapsed = (j: JobDetail) => {
    const end = j.finished_at ? new Date(j.finished_at).getTime() : Date.now();
    const s = Math.max(0, Math.round((end - new Date(j.started_at!).getTime()) / 1000));
    return s < 60 ? `${s}s` : `${Math.floor(s / 60)}m ${s % 60}s`;
  };
  const latest = (t: Track) => {
    for (let i = log.length - 1; i >= 0; i--) if (log[i].title === t.title) return log[i];
  };

  const by = (ts: Track[], ...st: string[]) => ts.filter((t) => st.includes(t.status));
  const inList = (t: Track) => t.found_later || ["done", "have", "duplicate"].includes(t.status);
  const who = (t: Track) => t.artists.join(", ");
  const why: Record<string, string> = {
    no_match: "no match",
    ambiguous: "ambiguous",
    not_stocked: "not on Monochrome",
    lossy_only: "only lossy on Monochrome",
    failed: "failed",
  };
</script>

<div class="band">
  <div class="page head">
    <p><a href="#/">All jobs</a></p>
    {#if job}<h1>{job.name || job.url}</h1>{/if}
  </div>
</div>
{#if job?.tracks.length}
  <div class="profile">
    <div class="page">
      <DepthProfile tracks={job.tracks} />
      <ProfileKey />
    </div>
  </div>
{/if}

<div class="page body">
  {#if job}
    <p class="muted">
      {job.kind} · <span class="chip {job.status}">{job.status}</span>
      {#if job.total}· {job.total} tracks{/if}
      {#if job.kind === "playlist" && job.total}· {job.tracks.filter(inList).length} of {job.total} in the playlist{/if}
    </p>
    {#if job.kind === "playlist" && job.url.startsWith("http")}
      <p class="muted">Navidrome imports this playlist from its playlist file in the library, after its next scan.</p>
    {/if}
    <p class="muted">
      queued {when(job.created_at)}
      {#if job.started_at}· started {when(job.started_at)}{/if}
      {#if job.finished_at}· finished {when(job.finished_at)}{/if}
      {#if job.started_at}· {job.finished_at ? "took" : "running for"} {elapsed(job)}{/if}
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
    {@const bad = job.tracks.filter(isProblem)}
    {@const ok = job.tracks.filter(inList)}

    {#if job.status === "resolving"}
      <Loading label="Looking up the tracks and checking the library" />
    {/if}

    {#if now.length}
      <h2>Downloading ({now.length})</h2>
      {#each now as t (t.pos)}
        <div class="t" data-track>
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
            {:else if latest(t)}
              {@const e = latest(t)!}
              <span class:error={e.problem} class:muted={!e.problem} title={e.msg}>{e.msg}</span>
            {/if}
          </span>
        </div>
      {/each}
    {/if}

    {#if bad.length}
      <h2>Not fetched ({bad.length})</h2>
      {#each bad as t (t.pos)}
        <div class="t">
          <span>{t.title}</span>
          <span class="muted">{who(t)}</span>
          <span class="error" title={t.reason}>{why[t.status]}{t.reason ? `: ${t.reason}` : ""}</span>
        </div>
      {/each}
    {/if}

    <div class="folded">
      {#if next.length}
        <details>
          <summary>Still to do ({next.length})</summary>
          {#each next as t (t.pos)}
            <div class="t"><span>{t.title}</span><span class="muted">{who(t)}</span></div>
          {/each}
        </details>
      {/if}
      {#if ok.length}
        <details>
          <summary>Passed ({ok.length})</summary>
          {#each ok as t (t.pos)}
            <div class="t">
              <span>{t.title}</span>
              <span class="muted">{who(t)}</span>
              <span class="muted">
                {#if t.found_later}found later{:else if t.status === "done"}{t.bytes ? `downloaded, ${size(t.bytes)}` : "already in the library"}{:else}{t.status === "have" ? "already had" : "repeat"}{/if}
              </span>
            </div>
          {/each}
        </details>
      {/if}
    </div>

    <h2>Log ({log.length})</h2>
    {#if log.length}
      <ScrollArea class="log">
        <ScrollAreaViewport role="region" aria-label="Job log">
          <ScrollAreaContent>
            <ol>
              {#each [...log].reverse() as e (e.seq)}
                <li class:error={e.problem}>
                  <span class="muted">{at(e.at)}</span>
                  {#if e.title}<strong>{e.title}</strong>{/if}
                  {e.msg}
                </li>
              {/each}
            </ol>
          </ScrollAreaContent>
        </ScrollAreaViewport>
        <ScrollAreaScrollbar>
          <ScrollAreaThumb />
        </ScrollAreaScrollbar>
      </ScrollArea>
    {:else}
      <p class="muted">Nothing logged yet. The log is kept in memory and clears when dredge restarts.</p>
    {/if}
  {:else if error}
    <p class="error">{error}</p>
  {:else}
    <Loading label="Loading job" />
  {/if}
</div>

<style>
  .head {
    display: grid;
    gap: 0.4rem;
    padding-block: 0.4rem 1.2rem;
  }
  h1 {
    overflow-wrap: anywhere;
  }
  .profile {
    border-top: 1.5px solid var(--ui-foreground);
    background: var(--ui-muted);
  }
  .profile .page {
    display: grid;
    gap: 0.5rem;
    padding-bottom: 1rem;
  }
  .body {
    padding-top: 1.5rem;
  }
  .folded {
    margin-top: 1.75rem;
  }
  .folded summary {
    font-size: 1.05rem;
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
  :global(.log) {
    height: 24rem;
    border: 1px solid var(--ui-border);
    border-radius: var(--ui-radius);
  }
  :global(.log [data-slot="scroll-area-viewport"]) {
    width: 100%;
    height: 100%;
  }
  ol {
    list-style: none;
    margin: 0;
    padding: 0.4rem 0.6rem;
    font-family: ui-monospace, monospace;
    font-size: 0.82rem;
  }
  li {
    padding: 0.1rem 0;
  }
</style>
