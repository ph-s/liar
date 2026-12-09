// The talk, present.html: one slide at a time on a stage of 1280 by 720, scaled to the window, with
// a bar of buttons, the keys a presenter expects, and the slide's number in the address, so a
// reload keeps the place.
//
// A terminal on a slide waits for the presenter: the first "next" on that slide (a key, a clicker
// or the bar's button) starts its typing, and the one after moves on. A click on the slide starts
// it too. Without that, it would type while the presenter is still on the slide's
// first sentence. The title's logo (data-horns) turns into its twin on the first "next" in the
// same way, and "previous" turns it back. A slide whose parts are steps (data-steps, the import's) shows one part at a
// time: each "next" shows the next part and starts its terminal, and "previous" goes back a part.
//
// The stage is 1280 by 720, so a screen taller than wide, a phone held upright, shows a note to
// turn it instead. A touch screen has no arrow keys: a swipe sideways moves, and so does a tap on
// a bar's arrow. Without this script, present.html stays one page to scroll.
(() => {
  "use strict";

  const slides = [...document.querySelectorAll(".deck > .slide")];
  if (!slides.length) return;

  const root = document.documentElement;

  const el = (tag, cls, text) => {
    const e = document.createElement(tag);
    if (cls) e.className = cls;
    if (text !== undefined) e.textContent = text;
    return e;
  };
  const button = (text, label, act) => {
    const b = el("button", "", text);
    b.type = "button";
    if (label) b.setAttribute("aria-label", label);
    b.addEventListener("click", act);
    return b;
  };

  const W = 1280;
  const H = 720;
  const clamp = (i) => Math.max(0, Math.min(slides.length - 1, i));
  const title = (i) => slides[i].querySelector("h2")?.textContent.trim() || `Slide ${i + 1}`;
  const fromHash = () => {
    const m = /^#slide-(\d+)$/.exec(location.hash);
    return m ? clamp(Number(m[1]) - 1) : 0;
  };

  let at = fromHash();
  const listeners = [];
  const go = (i) => {
    at = clamp(i);
    history.replaceState(null, "", `#slide-${at + 1}`);
    for (const f of listeners) f(at);
  };
  // forward and back are "next" and "previous": the deck's own, which can start a terminal or move
  // a step.
  let forward = () => go(at + 1);
  let back = () => go(at - 1);
  window.addEventListener("hashchange", () => go(fromHash()));

  const actions = {};

  // The keys. A key typed into a control is the control's: Space and
  // Enter press a focused card or button. The arrows have no use in this page's controls, so they
  // always move.
  document.addEventListener("keydown", (e) => {
    if (e.altKey || e.ctrlKey || e.metaKey) return;
    const inControl = e.target.closest?.('button, a, input, label, select, textarea, summary, [role="button"]');
    const moves = {
      ArrowRight: 1,
      ArrowDown: 1,
      PageDown: 1,
      ArrowLeft: -1,
      ArrowUp: -1,
      PageUp: -1,
    };
    let by = null;
    if (e.key in moves) by = moves[e.key];
    else if (e.key === " " && !inControl) by = e.shiftKey ? -1 : 1;
    else if (e.key === "Home") by = -at;
    else if (e.key === "End") by = slides.length - 1 - at;
    // On the page to scroll, the keys scroll it, as on any page.
    if (!root.classList.contains("presenting")) return;
    if (by !== null) {
      e.preventDefault();
      if (by === 1) forward();
      else if (by === -1) back();
      else go(at + by);
      return;
    }
    if (e.target.closest?.("input, select, textarea")) return;
    const key = e.key.toLowerCase();
    if (key in actions) {
      e.preventDefault();
      actions[key]();
    }
  });

  deck();

  function deck() {
    const said = el("p", "vh");
    said.setAttribute("aria-live", "polite");
    const bar = el("nav", "talk-bar");
    bar.setAttribute("aria-label", "Talk");
    const where = el("span", "where");

    const fullScreen = () => {
      if (!document.fullscreenEnabled) return;
      if (document.fullscreenElement) document.exitFullscreen();
      else root.requestFullscreen().catch(() => {});
    };
    actions.f = fullScreen;

    const fullButton = button("Full screen", "", fullScreen);
    fullButton.title = "F";
    const keys = el("span", "keys", "Arrow keys move");
    const home = el("a", "", "Close");
    home.href = "./";
    bar.append(
      button("←", "Previous slide", () => go(at - 1)),
      where,
      button("→", "Next", () => forward()),
      keys,
    );
    if (document.fullscreenEnabled) bar.append(fullButton);
    bar.append(home);
    const turn = el("div", "talk-turn");
    const ask = el("p", "", "Turn your screen horizontally, or make the window wider, to see the slides.");
    const leave = el("a", "", "Close");
    leave.href = "./";
    turn.append(ask, leave);
    document.body.append(bar, turn, said);

    // site.js marks a terminal data-hold="waiting" until it plays, and plays it on liar:play. A
    // terminal in a step not shown yet has no box, and waits for its step.
    const held = () =>
      [...slides[at].querySelectorAll('.term[data-hold="waiting"]')].find((t) => t.getClientRects().length);
    const play = () => {
      const term = held();
      if (!term) return false;
      term.dispatchEvent(new Event("liar:play"));
      said.textContent = "The terminal types";
      return true;
    };

    // Each file and terminal of a slide built in steps shows the lines that tell its story, the rest
    // folded. Its title bar shows it whole and alone, at the full width and height of the step, so a
    // presenter can answer a question about any line. The same bar again, or another step, puts the
    // step back as it was, and folds again any line opened one fold at a time; the first click on a
    // part with such a line does that too. The part shown whole is marked "wide", and a part with a
    // line opened by hand "opened".
    const whole = (b, part) => {
      b.dispatchEvent(new Event("liar:fold", { bubbles: true }));
      for (const p of b.querySelectorAll(".wide, .opened")) p.classList.remove("wide", "opened");
      if (part) {
        // A file opens at the lines the step showed, so the presenter does not lose them.
        const kept = part.querySelector(".ln:not(.hid, .fold-mark)");
        part.classList.add("wide");
        part.dispatchEvent(new Event("liar:unfold", { bubbles: true }));
        const pre = kept?.closest("pre");
        if (pre) pre.scrollTop = kept.offsetTop - pre.clientHeight / 3;
      }
      for (const c of b.querySelectorAll("[aria-expanded]")) {
        c.setAttribute("aria-expanded", String(c.closest(".editor, .term") === part));
      }
    };
    for (const b of document.querySelectorAll(".talk-build")) {
      for (const part of b.querySelectorAll(".editor, .term")) {
        const bar = part.querySelector(":scope > figcaption, :scope > .term-bar");
        if (!bar) continue;
        // A terminal's bar holds its own buttons, so its title is the control a keyboard reaches.
        const control = bar.matches(".term-bar") ? bar.querySelector(".title") : bar;
        control.setAttribute("role", "button");
        control.tabIndex = 0;
        control.title = "Show it whole, or put it back";
        const toggle = () => {
          if (!root.classList.contains("presenting")) return;
          whole(b, part.matches(".wide, .opened") ? null : part);
        };
        part.addEventListener("click", (e) => {
          if (e.target.closest(".unfold, .replay.all")) part.classList.add("opened");
        });
        bar.addEventListener("click", (e) => {
          if (e.target.closest("button")) return;
          // The bar's click is not the slide's, which would start a terminal.
          e.stopPropagation();
          toggle();
        });
        control.addEventListener("keydown", (e) => {
          if (e.key !== "Enter" && e.key !== " ") return;
          e.preventDefault();
          toggle();
        });
      }
      whole(b, null);
    }

    // The steps of a slide that has them, and the one it shows, kept on the slide so that a
    // presenter who comes back finds the step they left.
    const steps = () => slides[at].querySelector("[data-steps]");
    const stepOf = (b) => Number(b.dataset.at || 1);
    const stepName = (n) => slides[at].querySelector(`li[data-step="${n}"]`)?.textContent.trim() || `step ${n}`;
    const showStep = (b, n) => {
      b.dataset.at = String(n);
      whole(b, null);
      for (const part of b.querySelectorAll(":scope > [data-step]")) part.classList.toggle("shown", part.dataset.step === String(n));
      for (const li of slides[at].querySelectorAll("li[data-step]")) li.classList.toggle("on", li.dataset.step === String(n));
    };
    const step = (by) => {
      const b = steps();
      if (!b || !root.classList.contains("presenting")) return false;
      const n = stepOf(b) + by;
      if (n < 1 || n > Number(b.dataset.steps)) return false;
      showStep(b, n);
      said.textContent = `Step ${n}: ${stepName(n)}`;
      // The click that shows a step is the click that starts its terminal.
      if (by > 0) play();
      return true;
    };
    // The logo on the title slide turns into its twin, or back.
    const mark = () => slides[at].querySelector(".lockup[data-horns]");
    const horns = (on) => {
      const m = mark();
      if (!m || !root.classList.contains("presenting") || m.classList.contains("horns") === on) return false;
      m.classList.toggle("horns", on);
      return true;
    };

    // The integrations, while one is not yet a mock: a click starts the swaps the landing page makes
    // by itself, and a click while they run makes the rest at once.
    const envs = () => {
      const e = slides[at].querySelector(".envs[data-manual]");
      return e && root.classList.contains("presenting") && e.querySelector(".dep input:not(:checked)") ? e : null;
    };
    const swap = () => {
      const e = envs();
      if (!e) return false;
      e.dispatchEvent(new Event("liar:swap"));
      said.textContent = "The integrations turn into mocks";
      return true;
    };

    forward = () => play() || horns(true) || swap() || step(1) || go(at + 1);
    back = () => step(-1) || horns(false) || go(at - 1);
    // A click on the slide starts its terminal or its swaps, unless it was meant for a link or a
    // control.
    document.querySelector(".deck").addEventListener("click", (e) => {
      if (!e.target.closest('a, button, label, input, [role="button"]')) play() || horns(true) || swap();
    });
    // The stage takes the window less the bar.
    const fit = () => {
      root.classList.toggle("turn", window.innerHeight > window.innerWidth);
      const room = Math.max(120, window.innerHeight - bar.offsetHeight);
      const s = Math.min(window.innerWidth / W, room / H);
      root.style.setProperty("--fit", String(s));
      root.style.setProperty("--top", `${Math.max(0, (room - H * s) / 2)}px`);
    };

    let first = true;
    listeners.push((i) => {
      slides.forEach((s, n) => s.classList.toggle("current", n === i));
      const b = steps();
      if (b) showStep(b, stepOf(b));
      where.textContent = `${i + 1} / ${slides.length}`;
      fit();
      if (first) {
        first = false;
        return;
      }
      said.textContent = `Slide ${i + 1} of ${slides.length}: ${title(i)}`;
      // The slide takes the focus, so Tab goes on to its links and cards, and a screen reader
      // starts at its top.
      if (root.classList.contains("presenting")) slides[i].focus({ preventScroll: true });
    });

    root.classList.add("presenting");
    for (const s of slides) s.setAttribute("tabindex", "-1");
    window.addEventListener("resize", fit);
    window.addEventListener("orientationchange", fit);
    fit();

    // A swipe sideways moves, unless it began in a panel that scrolls, where it scrolls.
    let from = null;
    const deckEl = document.querySelector(".deck");
    deckEl.addEventListener(
      "touchstart",
      (e) => {
        const t = e.touches[0];
        from = e.touches.length === 1 && !e.target.closest("pre, .panes") ? [t.clientX, t.clientY] : null;
      },
      { passive: true },
    );
    deckEl.addEventListener("touchend", (e) => {
      if (!from) return;
      const t = e.changedTouches[0];
      const dx = t.clientX - from[0];
      const dy = t.clientY - from[1];
      from = null;
      if (Math.abs(dx) < 60 || Math.abs(dx) < 2 * Math.abs(dy)) return;
      if (dx < 0) forward();
      else back();
    });
    go(at);
  }
})();
