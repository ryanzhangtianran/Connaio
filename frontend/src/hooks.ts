import { useCallback, useEffect, useLayoutEffect, useRef, useState, type CSSProperties } from "react";
import { Events } from "@wailsio/runtime";

// on subscribes to an event the Go side declares (application.RegisterEvent), so a misspelt name
// fails to compile and the callback gets the typed data; it returns the unsubscribe.
export const on = <K extends keyof Events.CustomEvents>(name: K, cb: (data: Events.CustomEvents[K]) => void) =>
  Events.On(name, (e) => cb(e.data));

// usePoll calls fn now and again ms after each call settles while enabled (the latest fn, so it may
// close over state). Runs never overlap, and none start while the document is hidden; the first
// one after it becomes visible again runs at once.
export function usePoll(fn: () => void | Promise<unknown>, ms: number, enabled = true) {
  const latest = useRef(fn);
  latest.current = fn;
  const interval = useRef(ms);
  interval.current = ms;
  useEffect(() => {
    if (!enabled) return;
    let timer: ReturnType<typeof setTimeout> | undefined;
    let stopped = false, inflight = false; // inflight: a visibility change mustn't start a second loop
    const run = () => {
      if (stopped || document.hidden || inflight) return;
      inflight = true;
      Promise.resolve()
        .then(() => latest.current())
        .catch(() => {})
        .finally(() => { inflight = false; if (!stopped) timer = setTimeout(run, interval.current); });
    };
    const visible = () => { if (!document.hidden) { clearTimeout(timer); run(); } };
    document.addEventListener("visibilitychange", visible);
    run();
    return () => { stopped = true; clearTimeout(timer); document.removeEventListener("visibilitychange", visible); };
  }, [enabled]);
}

// useClickAway calls close on any document click while open: menus and popovers that dismiss on
// a click elsewhere; the opener stops its own click's propagation.
export function useClickAway(open: boolean, close: () => void) {
  const latest = useRef(close);
  latest.current = close;
  useEffect(() => {
    if (!open) return;
    const onDocClick = () => latest.current();
    document.addEventListener("click", onDocClick);
    return () => document.removeEventListener("click", onDocClick);
  }, [open]);
}

// useConfirm asks once more before a destructive action: confirm(key, run) arms key the first time
// (show 确认… while armed === key), runs it the second; 3 seconds or a click elsewhere disarm it.
export function useConfirm(): [string, (key: string, run: () => void) => void] {
  const [armed, setArmed] = useState("");
  useEffect(() => {
    if (!armed) return;
    const off = () => setArmed("");
    const t = setTimeout(off, 3000);
    const away = setTimeout(() => document.addEventListener("click", off)); // not the arming click itself
    return () => { clearTimeout(t); clearTimeout(away); document.removeEventListener("click", off); };
  }, [armed]);
  return [armed, (key, run) => { if (armed === key) { setArmed(""); run(); } else setArmed(key); }];
}

// useCachedURL is fetch(key)'s data URL (an icon from Go), fetched once per key for the app's
// lifetime; none ("") is not kept, so the next mount asks again (the core may not have been up).
const urls = new Map<string, Promise<string>>();
export function useCachedURL(key: string | undefined, fetch: (key: string) => Promise<string>) {
  const [src, setSrc] = useState<string>();
  useEffect(() => {
    if (!key) { setSrc(undefined); return; }
    let alive = true;
    setSrc(undefined);
    if (!urls.has(key)) urls.set(key, fetch(key).catch(() => "").then((u) => { if (!u) urls.delete(key); return u; }));
    urls.get(key)!.then((u) => alive && setSrc(u));
    return () => { alive = false; };
  }, [key]);
  return src;
}

// useDirty is true once any of deps has changed since mount: a form with edits to protect.
export function useDirty(deps: unknown[]) {
  const initial = useRef(deps); // compared, not counted: StrictMode runs the mount effect twice
  return deps.some((d, i) => !Object.is(d, initial.current[i]));
}

// useFlip slides a list's rows to where a change put them instead of letting them jump: capture()
// reads where the container's [data-flip] children are just before the change, and once React has
// laid the list out again each row that moved starts from there and slides home. Positions are
// read at the change, not at the last render, so a <details> opened in between doesn't skew them.
const lessMotion = matchMedia("(prefers-reduced-motion: reduce)");
export function useFlip<T extends HTMLElement>() {
  const ref = useRef<T>(null);
  const before = useRef<Map<string, number> | null>(null);
  const tops = () => {
    const el = ref.current, out = new Map<string, number>();
    if (!el) return out;
    const top = el.getBoundingClientRect().top;
    el.querySelectorAll<HTMLElement>(":scope > [data-flip]").forEach((c) => out.set(c.dataset.flip!, c.getBoundingClientRect().top - top));
    return out;
  };
  useLayoutEffect(() => {
    const was = before.current;
    if (!was) return;
    before.current = null;
    if (lessMotion.matches) return; // the system asks for less motion: rows take their places at once
    const el = ref.current;
    if (!el) return;
    for (const [key, top] of tops()) {
      const from = was.get(key);
      if (from === undefined || from === top) continue;
      el.querySelector<HTMLElement>(`:scope > [data-flip="${CSS.escape(key)}"]`)
        ?.animate([{ transform: `translateY(${from - top}px)` }, { transform: "none" }], { duration: 320, easing: "cubic-bezier(.2, .8, .2, 1)" });
    }
  });
  return { ref, capture: () => { before.current = tops(); } };
}

// useWholeRows caps a scrolling list at as many whole rows as its box holds, so none shows cut off
// at the bottom whatever the window's height; the room left under the last one stays empty. Its
// .whole-rows scroll-snap keeps the rows whole as it scrolls, the cap being whole rows tall. The
// list wants no bottom padding: the next row would show through it.
export function useWholeRows<T extends HTMLElement>() {
  const nodeRef = useRef<T | null>(null);
  const roRef = useRef<ResizeObserver | null>(null);
  const fit = useCallback(() => {
    const el = nodeRef.current;
    if (!el) return;
    el.style.maxHeight = "";
    const rows = el.children as HTMLCollectionOf<HTMLElement>;
    if (rows.length < 2) return;
    const firstTop = rows[0].offsetTop;
    let pitch = 0;
    for (let i = 1; i < rows.length; i++) {
      if (rows[i].offsetTop > firstTop) {
        pitch = rows[i].offsetTop - firstTop;
        break;
      }
    }
    if (pitch <= 0) return;
    const s = getComputedStyle(el), pad = parseFloat(s.paddingTop) + parseFloat(s.paddingBottom);
    const first = rows[0].offsetHeight;
    const totalRows = Math.ceil((rows[rows.length - 1].offsetTop - firstTop) / pitch) + 1;
    const n = Math.max(1, Math.floor((el.clientHeight - pad - first) / pitch) + 1);
    if (n < totalRows) el.style.maxHeight = `${pad + first + (n - 1) * pitch}px`;
  }, []);
  useLayoutEffect(fit); // the rows change with the data
  useEffect(() => () => { roRef.current?.disconnect(); roRef.current = null; }, []);
  return useCallback((node: T | null) => {
    roRef.current?.disconnect();
    roRef.current = null;
    nodeRef.current = node;
    if (node?.parentElement) {
      const ro = new ResizeObserver(fit);
      ro.observe(node.parentElement);
      roRef.current = ro;
      fit();
    }
  }, [fit]);
}

// anchorPos places a fixed popover beside el, clamped to the viewport and flipping upward near the bottom.
export function anchorPos(el: HTMLElement, width: number, maxHeight = 320): CSSProperties {
  const r = el.getBoundingClientRect();
  const left = Math.min(r.left, Math.max(8, window.innerWidth - width - 8));
  const up = r.bottom + maxHeight > window.innerHeight - 12 && r.top > window.innerHeight - r.bottom;
  return up
    ? { position: "fixed", left, bottom: window.innerHeight - r.top + 4, top: "auto", marginTop: 0 }
    : { position: "fixed", left, top: r.bottom + 4, marginTop: 0 };
}
