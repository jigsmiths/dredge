<script lang="ts">
  import { api, apiKey, Unauthorized, active, type Job, type Wanted } from "./api";
  import { Button } from "@ui-sdk/svelte/button";
  import { OverlayHost } from "@ui-sdk/svelte/overlays";
  import { Tabs, TabsList, TabsPanel, TabsTab } from "@ui-sdk/svelte/tabs";
  import ApiKeyForm from "./ApiKeyForm.svelte";
  import CurrentJobs from "./CurrentJobs.svelte";
  import JobDetail from "./JobDetail.svelte";
  import JobHistory from "./JobHistory.svelte";
  import MonochromeSession from "./MonochromeSession.svelte";
  import Recs from "./Recs.svelte";
  import Search from "./Search.svelte";
  import WantedList from "./WantedList.svelte";

  let jobs = $state<Job[]>([]);
  let wanted = $state<Wanted[]>([]);
  let error = $state("");
  let needKey = $state(false);
  let rejected = $state(false);
  let changingKey = $state(false);
  let loaded = $state(false);
  let selected = $state<number | null>(null);
  let recs = $state(false);
  let version = $state("");
  let handoff = $state("");

  fetch("/health")
    .then((r) => r.json())
    .then((h) => (version = h.version ?? ""))
    .catch(() => {});

  const dropSessionFromHistory = () =>
    window.history.replaceState(null, "", location.pathname + location.search + "#/");

  const fromHash = () => {
    const s = location.hash.match(/^#\/monochrome-session\?s=([^&]+)/);
    if (s) {
      handoff = decodeURIComponent(s[1]);
      dropSessionFromHistory();
    }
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
      fail(e);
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
    if (e instanceof Unauthorized) {
      needKey = true;
      rejected = apiKey.get() !== "";
    } else error = (e as Error).message;
  }

  function saved() {
    changingKey = false;
    refresh();
  }

  function show(tab: string | null) {
    location.hash = tab === "recs" ? "#/recs" : "#/";
  }

  const release = $derived(version.match(/^v?(\d+\.\d+\.\d+)$/)?.[1]);
  const current = $derived(jobs.filter(active));
  const history = $derived(jobs.filter((j) => !active(j)));
</script>

<main>
  <header>
    <h1><a href="#/">dredge</a></h1>
    {#if version}
      <a
        class="version"
        href={release && `https://github.com/jigsmiths/dredge/releases/tag/v${release}`}
        target="_blank"
        rel="noopener noreferrer">{version}</a
      >
    {/if}
    <Button onclick={() => (changingKey = !changingKey)}>Change key</Button>
  </header>

  {#if !loaded}
    <!-- wait for the first request so the key form does not flash -->
  {:else if needKey || changingKey}
    <ApiKeyForm rejected={rejected && needKey} onsave={saved} />
  {:else}
    <Tabs value={recs ? "recs" : "downloads"} onValueChange={show}>
      <TabsList aria-label="Sections">
        <TabsTab value="downloads">Downloads</TabsTab>
        <TabsTab value="recs">Recommendations</TabsTab>
      </TabsList>

      <TabsPanel value="downloads">
        {#if selected !== null}
          <JobDetail id={selected} />
        {:else}
          <MonochromeSession {handoff} onhandled={() => (handoff = "")} onfail={fail} />
          <Search bind:error onchange={refresh} onfail={fail} />
          <CurrentJobs jobs={current} {loaded} />
          <WantedList {wanted} onchange={refresh} onfail={fail} />
          <JobHistory jobs={history} {loaded} />
        {/if}
      </TabsPanel>

      <TabsPanel value="recs">
        {#if recs}<Recs />{/if}
      </TabsPanel>
    </Tabs>
  {/if}

  <OverlayHost />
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
    margin-bottom: 1rem;
  }
  h1 a {
    color: inherit;
    text-decoration: none;
  }
  .version {
    font-family: var(--ui-font-mono);
    font-size: 0.8rem;
    color: var(--ui-muted-foreground);
    text-decoration: none;
  }
  @media (max-width: 600px) {
    main {
      margin: 1rem auto;
    }
  }
  .version:hover {
    color: var(--ui-foreground);
    text-decoration: underline;
  }
</style>
