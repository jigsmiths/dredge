<script lang="ts">
  const entries = [
    ["fetched", "Downloaded, deeper is a larger file"],
    ["owned", "Already had"],
    ["missing", "Not fetched"],
    ["pending", "To do"],
  ];
</script>

<p class="muted key">
  {#each entries as [kind, meaning] (kind)}<span><i class={kind}></i>{meaning}</span>{/each}
</p>

<style>
  .key {
    display: flex;
    flex-wrap: wrap;
    gap: 0.2rem 1.1rem;
  }
  .key span {
    display: inline-flex;
    align-items: center;
    gap: 0.45rem;
  }
  i {
    width: 0.75rem;
    height: 0.75rem;
  }
  .fetched {
    background: var(--deep);
  }
  .owned {
    background: var(--land);
  }
  .missing {
    border: 2px solid var(--ui-destructive);
    border-top: 0;
  }
  .pending {
    width: 5px;
    height: 5px;
    border-radius: 50%;
    background: var(--ui-muted-foreground);
  }
</style>
