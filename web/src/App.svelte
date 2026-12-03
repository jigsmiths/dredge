<script lang="ts">
  import { api, apiKey, Unauthorized, active, ago, clock, isLink, type Hit, type Job, type Wanted } from "./api";
  import { Button } from "@ui-sdk/svelte/button";
  import JobDetail from "./JobDetail.svelte";
  import Loading from "./Loading.svelte";
  import Recs from "./Recs.svelte";

  let jobs = $state<Job[]>([]);
  let wanted = $state<Wanted[]>([]);
  let checking = $state(false);
  let wantTitle = $state("");
  let wantArtist = $state("");
  let link = $state("");
  let error = $state("");
  let needKey = $state(false);
  let keyInput = $state("");
  let selected = $state<number | null>(null);
  let hits = $state<Hit[] | null>(null);
  let searched = $state("");
  let busy = $state(false);
  let searching = $state("");
  let wanting = $state(false);
  let loaded = $state(false);
  let version = $state("");
  let recs = $state(false);

  fetch("/health")
    .then((r) => r.json())
    .then((h) => (version = h.version ?? ""))
    .catch(() => {});

  const fromHash = () => {
    const m = location.hash.match(/^#\/jobs\/(\d+)$/);
    selected = m ? Number(m[1]) : null;
    recs = location.hash === "#/recs";
  };
  fromHash();

  async function refresh() {
    try {
      [jobs, wanted] = await Promise.all([api.list(), api.wanted()]);
      needKey = false;
      error = "";
    } catch (e) {
      if (e instanceof Unauthorized) needKey = true;
      else error = (e as Error).message;
    } finally {
      loaded = true;
    }
  }

  $effect(() => {
    refresh();
    const t = setInterval(refresh, 3000);
    window.addEventListener("hashchange", fromHash);
    return () => {
      clearInterval(t);
      window.removeEventListener("hashchange", fromHash);
    };
  });

  function fail(e: unknown) {
    if (e instanceof Unauthorized) needKey = true;
    else error = (e as Error).message;
  }

  // A link starts a download; anything else searches, and the user picks.
  async function go(e: SubmitEvent) {
    e.preventDefault();
    const text = link.trim();
    searching = text;
    busy = true;
    try {
      if (isLink(text)) {
        const j = await api.submit(text);
        link = "";
        hits = null;
        error = "";
        await refresh();
        location.hash = `#/jobs/${j.id}`;
      } else {
        hits = await api.search(text);
        searched = text;
        error = "";
        // "song by artist" or "artist - song" splits into the two fields; otherwise the artist is left to fill in
        const by = text.match(/^(.+?)\s+by\s+(.+)$/i);
        const dash = text.match(/^(.+?)\s+[-–]\s+(.+)$/);
        [wantTitle, wantArtist] = by ? [by[1], by[2]] : dash ? [dash[2], dash[1]] : [text, ""];
      }
    } catch (e) {
      fail(e);
    } finally {
      busy = false;
    }
  }

  async function pick(h: Hit) {
    try {
      const j = await api.submitTrack(h);
      link = "";
      hits = null;
      error = "";
      await refresh();
      location.hash = `#/jobs/${j.id}`;
    } catch (e) {
      fail(e);
    }
  }

  async function want(e: SubmitEvent) {
    e.preventDefault();
    wanting = true;
    try {
      await api.want(wantTitle, wantArtist);
      hits = null;
      link = "";
      error = "";
      await refresh();
    } catch (e) {
      fail(e);
    } finally {
      wanting = false;
    }
  }

  async function checkNow() {
    checking = true;
    try {
      await api.checkWanted();
      setTimeout(() => (checking = false), 5000);
    } catch (e) {
      checking = false;
      fail(e);
    }
  }

  async function unwant(w: Wanted) {
    try {
      await api.unwant(w.id);
      await refresh();
    } catch (e) {
      fail(e);
    }
  }

  function saveKey(e: SubmitEvent) {
    e.preventDefault();
    apiKey.set(keyInput.trim());
    keyInput = "";
    refresh();
  }

  const label = (j: Job) => j.name || j.url.replace(/^https:\/\/(open\.spotify\.com|listenbrainz\.org)\//, "");
  const c = (j: Job, k: string) => j.counts[k] ?? 0;
  const finished = (j: Job) => j.total - c(j, "pending") - c(j, "downloading");
  const problems = (j: Job) =>
    c(j, "failed") + c(j, "not_stocked") + c(j, "lossy_only") + c(j, "no_match") + c(j, "ambiguous");
  const current = $derived(jobs.filter(active));
  const history = $derived(jobs.filter((j) => !active(j)));
</script>

<main>
  <header>
    <h1><a href="#/">dredge</a></h1>
    {#if version}
      <a
        class="version"
        href={version === "dev" ? undefined : `https://github.com/jigsmiths/dredge/releases/tag/v${version}`}
        target="_blank"
        rel="noopener noreferrer">{version}</a
      >
    {/if}
    <a class="version" href="#/recs">recommendations</a>
  </header>

  {#if needKey}
    <form class="row" onsubmit={saveKey}>
      <input type="password" placeholder="API key" bind:value={keyInput} />
      <button>Save</button>
    </form>
  {/if}

  {#if recs}
    <Recs />
  {:else if selected !== null}
    <JobDetail id={selected} />
  {:else}
    <form class="row" onsubmit={go}>
      <input placeholder="Search for a song, or paste a Spotify or ListenBrainz link" bind:value={link} required />
      <Button type="submit" disabled={busy} focusableWhenDisabled>
        {#if busy}
          <span class="spinner" aria-hidden="true"></span>{isLink(searching) ? "Starting…" : "Searching…"}
        {:else}
          {isLink(link) ? "Download" : "Search"}
        {/if}
      </Button>
    </form>
    {#if busy}
      <Loading label={isLink(searching) ? "Starting the download" : `Searching for "${searching}"`} />
    {/if}
    {#if error}<p class="error">{error}</p>{/if}

    {#if hits}
      <h2>Results for "{searched}"</h2>
      {#each hits as h (h.isrc)}
        <div class="hit">
          <span class="name">{h.title}</span>
          <span class="muted">{h.artists.join(", ")} · {clock(h.duration_ms)}</span>
          <Button class="small" onclick={() => pick(h)} pendingAnnouncement="Starting the download">
            <span class="spinner" data-show="pending" aria-hidden="true"></span>Download
          </Button>
        </div>
      {:else}
        <p class="muted">Nothing downloadable found.</p>
      {/each}
      <p class="muted">Not here? Add it to the wanted list and dredge will keep looking.</p>
      <form class="row" onsubmit={want}>
        <input placeholder="Title" bind:value={wantTitle} required />
        <input placeholder="Artist" bind:value={wantArtist} required />
        <Button type="submit" disabled={wanting} focusableWhenDisabled>
          {#if wanting}
            <span class="spinner" aria-hidden="true"></span>Adding…
          {:else}
            Want this
          {/if}
        </Button>
      </form>
    {/if}

    <h2>Now</h2>
    {#each current as j (j.id)}
      <a class="job" href={`#/jobs/${j.id}`}>
        <span class="name">{label(j)}</span>
        <span class="chip {j.status}">{j.status}</span>
        {#if j.total}
          <progress max={j.total} value={finished(j)}></progress>
          <span class="meta">{finished(j)} of {j.total}</span>
        {/if}
      </a>
    {:else}
      {#if loaded}
        <p class="muted">Nothing running.</p>
      {:else}
        <Loading label="Loading jobs" />
      {/if}
    {/each}

    {#if wanted.length}
      <div class="heading">
        <h2>Wanted</h2>
        <Button class="small" onclick={checkNow} disabled={checking}>
          {#if checking}<span class="spinner" aria-hidden="true"></span>Checking{:else}Check now{/if}
        </Button>
      </div>
      <p class="muted">Not in the catalogue yet. Looked for again regularly and downloaded when found.</p>
      {#each wanted as w (w.id)}
        <div class="hit">
          <span class="name">{w.title}</span>
          <span class="muted"
            >{w.artists.join(", ")}{#if w.checked_at} · checked {ago(w.checked_at)}{/if}</span
          >
          <Button class="small" onclick={() => unwant(w)} pendingAnnouncement="Removing">
            <span class="spinner" data-show="pending" aria-hidden="true"></span>Remove
          </Button>
        </div>
      {/each}
    {/if}

    <h2>History</h2>
    {#each history as j (j.id)}
      <a class="job" href={`#/jobs/${j.id}`}>
        <span class="name">{label(j)}</span>
        <span class="chip {j.status}">{j.status}</span>
        <span class="meta">
          {c(j, "done")} downloaded, {c(j, "have")} already had{#if problems(j)}, {problems(j)} not
            fetched{/if}
          · {ago(j.finished_at ?? j.created_at)}
        </span>
      </a>
    {:else}
      {#if loaded}<p class="muted">No finished jobs yet.</p>{/if}
    {/each}
  {/if}
</main>

<style>
  main {
    max-width: 760px;
    margin: 2rem auto;
    padding: 0 1rem;
  }
  header {
    display: flex;
    align-items: baseline;
    gap: 0.7rem;
  }
  h1 a {
    color: inherit;
    text-decoration: none;
  }
  .version {
    font-family: ui-monospace, monospace;
    font-size: 0.8rem;
    color: #888;
    text-decoration: none;
  }
  .version:hover {
    color: #ccc;
    text-decoration: underline;
  }
  h2 {
    font-size: 0.85rem;
    text-transform: uppercase;
    letter-spacing: 0.06em;
    color: #9a9a9a;
    margin: 1.8rem 0 0.5rem;
  }
  .row {
    display: flex;
    gap: 0.5rem;
    margin: 1rem 0;
  }
  input {
    flex: 1;
    padding: 0.55rem 0.7rem;
    background: #1e1e1e;
    color: inherit;
    border: 1px solid #333;
    border-radius: 6px;
  }
  button {
    padding: 0.55rem 1rem;
    background: #3a7;
    color: #fff;
    border: 0;
    border-radius: 6px;
    cursor: pointer;
  }
  .hit {
    display: grid;
    grid-template-columns: 1.6fr 1.4fr auto;
    gap: 0.8rem;
    align-items: center;
    padding: 0.5rem 0.8rem;
    margin-bottom: 0.3rem;
    background: #1b1b1b;
    border-radius: 6px;
  }
  .hit .muted {
    grid-column: auto;
  }
  .heading {
    display: flex;
    align-items: baseline;
    justify-content: space-between;
  }
  .job {
    display: grid;
    grid-template-columns: 1fr auto;
    gap: 0.2rem 0.8rem;
    padding: 0.7rem 0.8rem;
    margin-bottom: 0.4rem;
    background: #1b1b1b;
    border-radius: 6px;
    color: inherit;
    text-decoration: none;
  }
  .job:hover {
    background: #232323;
  }
  .name {
    font-weight: 500;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .meta,
  .muted {
    color: #9a9a9a;
    font-size: 0.85rem;
    grid-column: 1 / -1;
  }
  progress {
    grid-column: 1 / -1;
    width: 100%;
    height: 6px;
  }
  .error {
    color: #cf6679;
  }
</style>
