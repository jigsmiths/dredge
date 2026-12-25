<script lang="ts">
  import { isProblem, size, type Track } from "./api";

  let { tracks }: { tracks: Track[] } = $props();

  const labelledFrom = 8;
  const gapUpTo = 120;
  const columnRem = 1.75;

  type Kind = "fetched" | "owned" | "downloading" | "missing" | "pending";
  const words: Record<Kind, string> = {
    fetched: "downloaded",
    owned: "already in the library",
    downloading: "downloading",
    missing: "not fetched",
    pending: "still to do",
  };

  function kind(t: Track): Kind {
    if (isProblem(t)) return "missing";
    if (t.status === "downloading") return "downloading";
    if (t.status === "pending") return "pending";
    return t.status === "done" && t.bytes ? "fetched" : "owned";
  }

  const weight = (t: Track) => (kind(t) === "downloading" ? t.bytes_total : t.bytes) ?? 0;

  const ordered = $derived([...tracks].sort((a, b) => a.pos - b.pos));
  const deepest = $derived(Math.max(1, ...tracks.map(weight)));
  const summary = $derived.by(() => {
    const parts = (Object.keys(words) as Kind[])
      .map((k) => [tracks.filter((t) => kind(t) === k).length, words[k]] as const)
      .filter(([n]) => n)
      .map(([n, what]) => `${n} ${what}`);
    return `${tracks.length} track${tracks.length === 1 ? "" : "s"} in playlist order: ${parts.join(", ")}`;
  });

  const depth = (t: Track) => (weight(t) ? `${(100 * weight(t)) / deepest}%` : undefined);
  const filled = (t: Track) => `${t.bytes_total ? (100 * (t.bytes_done ?? 0)) / t.bytes_total : 0}%`;
  const tip = (t: Track) =>
    `${t.pos}. ${t.title}, ${t.artists.join(", ")}: ${kind(t) === "fetched" ? size(t.bytes) : words[kind(t)]}`;
</script>

{#if tracks.length}
  <div class="profile" style:max-width="{tracks.length * columnRem}rem">
    <div class="columns" class:packed={tracks.length > gapUpTo} role="img" aria-label={summary}>
      {#each ordered as t (t.pos)}
        <span data-column={kind(t)} title={tip(t)} style:height={depth(t)}
          >{#if kind(t) === "downloading"}<i style:height={filled(t)}></i>{/if}</span
        >
      {/each}
    </div>
    {#if tracks.length >= labelledFrom}
      <p class="ends muted" aria-hidden="true"><span>Track 1</span><span>Track {tracks.length}</span></p>
    {/if}
  </div>
{/if}

<style>
  .columns {
    display: flex;
    align-items: flex-start;
    gap: 2px;
    height: 9.5rem;
  }
  .packed {
    gap: 0;
  }
  .columns > span {
    position: relative;
    flex: 1;
    min-width: 0;
    min-height: 0.5rem;
  }
  [data-column="fetched"],
  [data-column="downloading"] i {
    background: var(--deep);
  }
  [data-column="owned"] {
    height: 0.9rem;
    background: var(--land);
  }
  [data-column="missing"] {
    height: 1.4rem;
    border: 2px solid var(--ui-destructive);
    border-top: 0;
  }
  [data-column="downloading"] {
    outline: 1.5px solid var(--deep);
    outline-offset: -1.5px;
  }
  [data-column="downloading"] i {
    position: absolute;
    inset: 0 0 auto;
  }
  [data-column="pending"]::before {
    content: "";
    position: absolute;
    top: 0.6rem;
    left: 50%;
    width: min(4px, 100%);
    height: 4px;
    translate: -50%;
    border-radius: 50%;
    background: var(--ui-muted-foreground);
  }
  .ends {
    display: flex;
    justify-content: space-between;
    margin-top: 0.35rem;
  }
  @media (max-width: 600px) {
    .columns {
      gap: 1px;
      height: 7.5rem;
    }
    .packed {
      gap: 0;
    }
  }
</style>
