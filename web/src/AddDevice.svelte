<script lang="ts">
  import { encode } from "uqr";
  import { Button } from "@ui-sdk/svelte/button";
  import CopyByHand from "./CopyByHand.svelte";

  let { apiKey }: { apiKey: string } = $props();

  let note = $state("");
  let byHand = $state(false);

  const link = $derived(`${location.origin}${location.pathname}#/key?k=${encodeURIComponent(apiKey)}`);
  const quietZone = 4;
  const code = $derived(encode(link, { border: quietZone }));
  const squares = $derived(
    code.data.flatMap((row, y) => row.flatMap((dark, x) => (dark ? [`M${x} ${y}h1v1h-1z`] : []))).join(""),
  );

  async function copy() {
    try {
      await navigator.clipboard.writeText(link);
      note = "Link copied.";
      byHand = false;
    } catch {
      note = "Could not copy the link. Select it below and copy it yourself.";
      byHand = true;
    }
  }
</script>

<div class="device">
  <p>Scan this with the other device, or open the link there. It unlocks dredge without typing the key.</p>
  <svg viewBox="0 0 {code.size} {code.size}" role="img" aria-label="QR code that unlocks dredge" shape-rendering="crispEdges">
    <path d={squares} />
  </svg>
  <div class="actions">
    <Button onclick={copy}>Copy link</Button>
    {#if note}<p class="muted" role="status">{note}</p>{/if}
  </div>
  {#if byHand}<CopyByHand label="Link for the other device" text={link} />{/if}
  <p class="error">The code contains your API key. Share it only with people who may use dredge.</p>
</div>

<style>
  .device {
    display: grid;
    gap: 0.9rem;
    justify-items: start;
  }
  /* Scanners need dark squares on a light ground, in the dark theme too. */
  svg {
    width: 12rem;
    background: #fff;
    fill: #000;
  }
  .actions {
    align-items: center;
  }
</style>
