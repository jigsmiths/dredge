<script lang="ts">
  import { api, apiKey, left, Unauthorized, active, type Job, type SessionStatus, type Wanted } from "./api";
  import { OverlayHost } from "@ui-sdk/svelte/overlays";
  import { Tabs, TabsList, TabsPanel, TabsTab } from "@ui-sdk/svelte/tabs";
  import ApiKeyForm from "./ApiKeyForm.svelte";
  import CurrentJobs from "./CurrentJobs.svelte";
  import JobDetail from "./JobDetail.svelte";
  import JobHistory from "./JobHistory.svelte";
  import MonochromeSession from "./MonochromeSession.svelte";
  import Recs from "./Recs.svelte";
  import Search from "./Search.svelte";
  import Settings from "./Settings.svelte";
  import UpNext from "./UpNext.svelte";
  import WantedList from "./WantedList.svelte";

  const pages: Record<string, string> = { "#/wanted": "wanted", "#/recs": "recs", "#/settings": "settings" };

  let jobs = $state<Job[]>([]);
  let wanted = $state<Wanted[]>([]);
  let session = $state<SessionStatus>({ state: "none" });
  let error = $state("");
  let needKey = $state(false);
  let rejected = $state(false);
  let firstRequestSettled = $state(false);
  let selected = $state<number | null>(null);
  let tab = $state("downloads");
  let wantedQuery = $state("");
  let version = $state("");
  let handoff = $state("");
  let renewing = $state(false);

  fetch("/health")
    .then((r) => r.json())
    .then((h) => (version = h.version ?? ""))
    .catch(() => {});

  function takeSecretFromHash(link: RegExp): string {
    const found = location.hash.match(link);
    if (!found) return "";
    window.history.replaceState(null, "", location.pathname + location.search + "#/");
    try {
      return decodeURIComponent(found[1]);
    } catch {
      return "";
    }
  }

  function fromHash() {
    const key = takeSecretFromHash(/^#\/key\?k=([^&]+)/);
    if (key) apiKey.set(key);
    handoff = takeSecretFromHash(/^#\/monochrome-session\?s=([^&]+)/) || handoff;
    const m = location.hash.match(/^#\/jobs\/(\d+)$/);
    selected = m ? Number(m[1]) : null;
    const [page, params] = location.hash.split("?");
    tab = pages[page] ?? "downloads";
    wantedQuery = tab === "wanted" ? (new URLSearchParams(params).get("q") ?? "") : "";
    if (key) refresh();
  }

  async function refresh() {
    try {
      [jobs, wanted, session] = await Promise.all([api.list(), api.wanted(), api.session()]);
      needKey = false;
      error = "";
    } catch (e) {
      fail(e);
    } finally {
      firstRequestSettled = true;
    }
  }

  fromHash();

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

  function show(next: string | null) {
    location.hash = next && next !== "downloads" ? `#/${next}` : "#/";
  }

  const current = $derived(jobs.filter(active));
  const history = $derived(jobs.filter((j) => !active(j)));
</script>

{#if firstRequestSettled && needKey}
  <ApiKeyForm {rejected} onsave={refresh} />
{:else if firstRequestSettled}
  <Tabs value={tab} onValueChange={show}>
    <header class="band">
      <div class="page bar">
        <a class="wordmark" href="#/">dredge</a>
        <TabsList aria-label="Sections">
          <TabsTab value="downloads">Downloads</TabsTab>
          <TabsTab value="wanted">Wanted{#if wanted.length}{" "}{wanted.length}{/if}</TabsTab>
          <TabsTab value="recs">Recommendations</TabsTab>
          <TabsTab value="settings">Settings</TabsTab>
        </TabsList>
        {#if session.state === "valid" || session.state === "none"}
          <button class="session" onclick={() => (renewing = true)}
            >{session.state === "valid" ? `Monochrome: ${left(session.expires!)} left` : "No Monochrome session"}</button
          >
        {/if}
      </div>
      <MonochromeSession
        bind:status={session}
        bind:open={renewing}
        {handoff}
        onhandled={() => (handoff = "")}
        onfail={fail}
      />
    </header>

    <main>
      <TabsPanel value="downloads">
        {#if selected !== null}
          <JobDetail id={selected} />
        {:else}
          <Search bind:error onchange={refresh} onfail={fail} />
          <CurrentJobs jobs={current} onfail={fail} />
          <div class="page lists">
            <div><JobHistory jobs={history} loaded={firstRequestSettled} /></div>
            <div><UpNext jobs={current} /></div>
          </div>
        {/if}
      </TabsPanel>

      <TabsPanel value="wanted">
        <div class="page body">
          {#if error}<p class="error" role="alert">{error}</p>{/if}
          <WantedList {wanted} query={wantedQuery} onchange={refresh} onfail={fail} />
        </div>
      </TabsPanel>

      <TabsPanel value="recs">
        <div class="page body"><Recs /></div>
      </TabsPanel>

      <TabsPanel value="settings">
        <div class="page body">
          {#if error}<p class="error" role="alert">{error}</p>{/if}
          <Settings {version} {session} onrenew={() => (renewing = true)} onchange={refresh} onfail={fail} />
        </div>
      </TabsPanel>
    </main>
  </Tabs>
{/if}

<OverlayHost />

<style>
  .bar {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.25rem 1.75rem;
    padding-block: 0.8rem;
  }
  .session {
    margin-inline-start: auto;
    padding: 0.5rem 0;
    border: 0;
    background: none;
    color: inherit;
    font: inherit;
    text-decoration: underline;
    text-underline-offset: 0.2em;
    cursor: pointer;
  }
  main {
    padding-bottom: 4rem;
  }
  .body {
    padding-top: 2.25rem;
  }
  .lists {
    display: grid;
    grid-template-columns: minmax(0, 1.8fr) minmax(0, 1fr);
    gap: 0 3rem;
  }
  @media (max-width: 760px) {
    .lists {
      grid-template-columns: minmax(0, 1fr);
    }
  }
  @media (max-width: 600px) {
    .bar :global([data-slot="tabs-list"]) {
      order: 1;
    }
  }
</style>
