// liar's landing page. The terminals type what the page's transcripts hold, the editor beside one
// lights up the lines that answered each request, code and output are coloured, coverage gets a
// meter, the lines a page folds wait behind a button, the agent's steps follow its demo, the
// install commands get a copy button, and the hero's integrations get one that swaps them all.
// Without this script, or under reduced motion, every transcript shows whole and nothing moves:
// the script adds motion and colour, never content, so a reader who has neither misses nothing.
(() => {
  "use strict";

  document.documentElement.classList.add("js");
  const still = window.matchMedia("(prefers-reduced-motion: reduce)").matches;
  const sleep = (ms) => new Promise((done) => setTimeout(done, ms));

  const el = (tag, cls, text) => {
    const e = document.createElement(tag);
    if (cls) e.className = cls;
    if (text !== undefined) e.textContent = text;
    return e;
  };

  // One live region says what a copy button did and how many integrations are mocked, so a
  // screen reader hears it.
  const said = el("p", "vh");
  said.setAttribute("aria-live", "polite");
  document.body.append(said);

  for (const panel of document.querySelectorAll(".install-panel")) {
    const code = panel.querySelector(":scope > code");
    if (!code || !navigator.clipboard) continue;
    const button = el("button", "copy", "Copy");
    button.type = "button";
    button.setAttribute("aria-label", "Copy the command");
    button.addEventListener("click", async () => {
      try {
        await navigator.clipboard.writeText(code.textContent.trim());
        button.textContent = said.textContent = "Copied";
      } catch {
        button.textContent = said.textContent = "Not copied";
      }
      setTimeout(() => (button.textContent = "Copy"), 1600);
    });
    panel.append(button);
  }

  // The colours, one rule per language. Each named group is a class, t-<name>: c a comment, k a
  // key, s a string, n a number or literal, w a keyword. A line is read on its own, which holds
  // for what this page shows: no string or comment here spans lines. A few rules over the three
  // languages the page shows, rather than a highlighter library that would outweigh the page.
  const str = String.raw`'(?:[^'\\]|\\.)*'|"(?:[^"\\]|\\.)*"`;
  const num = String.raw`\b(?:true|false|null)\b|-?\b\d+(?:\.\d+)*\b`;
  const RULES = {
    jsonnet: new RegExp(
      String.raw`(?<c>//.*)|(?<k>(?:${str})(?=\s*:)|\b[A-Za-z_]\w*(?=(?:\([^()]*\))?\s*:))|(?<s>${str})` +
        String.raw`|(?<w>\b(?:local|import|importstr|if|then|else|function|self|super|for|in|assert|error)\b)|(?<n>${num})`,
      "g",
    ),
    yaml: new RegExp(
      String.raw`(?<c>(?:^|(?<=\s))#.*)|(?<k>(?:${str})(?=:)|[$\w/{}.-]+(?=:(?:\s|$)))|(?<s>${str})|(?<n>${num})`,
      "g",
    ),
    json: new RegExp(String.raw`(?<k>"(?:[^"\\]|\\.)*"(?=:))|(?<s>"(?:[^"\\]|\\.)*")|(?<n>${num})`, "g"),
  };

  // paint returns text as a fragment of coloured spans, by one of RULES.
  const paint = (text, rule) => {
    const out = document.createDocumentFragment();
    let at = 0;
    for (const m of text.matchAll(rule)) {
      if (m.index > at) out.append(text.slice(at, m.index));
      const kind = Object.keys(m.groups).find((k) => m.groups[k] !== undefined);
      out.append(el("span", `t-${kind}`, m[0]));
      at = m.index + m[0].length;
    }
    if (at < text.length) out.append(text.slice(at));
    return out;
  };

  // paintOutput colours a line a command printed: liar's own name where it speaks, a JSON body,
  // and the status code curl's -w puts after it, green below 400 and red from there.
  const paintOutput = (text) => {
    const out = document.createDocumentFragment();
    const own = /^(liar(?: \w+)?:)(.*)$/.exec(text);
    if (own) {
      out.append(el("span", "t-liar", own[1]), own[2]);
      return out;
    }
    if (text === "^C") {
      out.append(el("span", "t-dim", text));
      return out;
    }
    const cover = /^coverage: (\d+) of (\d+)(.*)$/.exec(text);
    if (cover) {
      const [shown, all] = [Number(cover[1]), Number(cover[2])];
      const meter = el("span", shown === all ? "meter whole" : "meter");
      meter.style.setProperty("--share", `${Math.round((100 * shown) / all)}%`);
      meter.append(el("i"));
      out.append(el("span", "t-ok", "coverage:"), " ", el("strong", "", `${shown} of ${all}`), cover[3], meter);
      return out;
    }
    const word = /^(open|tests:) (.*)$/.exec(text);
    if (word) {
      out.append(el("span", word[1] === "open" ? "t-open" : "t-ok", word[1]), " ", word[2]);
      return out;
    }
    if (/^\d{3}$/.test(text)) {
      out.append(el("span", Number(text) < 400 ? "st st-ok" : "st st-err", text));
      return out;
    }
    if (/^[{[]/.test(text)) {
      const status = / (\d{3})$/.exec(text);
      const body = status ? text.slice(0, status.index) : text;
      out.append(paint(body, RULES.json));
      if (status) {
        out.append(" ", el("span", Number(status[1]) < 400 ? "st st-ok" : "st st-err", status[1]));
      }
      return out;
    }
    out.append(text || " ");
    return out;
  };

  // folds holds, for each editor's code and each terminal, what shows its folded lines and what
  // folds them again. A liar:unfold event sent to an element shows every folded line in it, and
  // liar:fold folds them again, so the talk's presenter can show a whole file and put it back.
  const folds = new Map();
  for (const type of ["fold", "unfold"]) {
    document.addEventListener(`liar:${type}`, (e) => {
      for (const [where, act] of folds) if (e.target.contains(where)) act[type]();
    });
  }

  // markedLines reads which lines of a block the page marks, as line numbers from 1, before
  // wrapping the lines throws the marks away: the agent's, <mark class="add">, and the ones to fold,
  // <span class="fold">, which hold whole lines, blank ones too.
  const markedLines = (code) => {
    const added = new Set();
    const folded = new Set();
    let n = 1;
    const walk = (node, inMark, inFold) => {
      for (const child of node.childNodes) {
        if (child.nodeType === Node.TEXT_NODE) {
          child.data.split("\n").forEach((part, i) => {
            if (i > 0) n++;
            if (inMark && part) added.add(n);
            if (inFold) folded.add(n);
          });
        } else {
          walk(child, inMark || child.matches("mark.add"), inFold || child.matches("span.fold"));
        }
      }
    };
    walk(code, false, false);
    return { added, folded };
  };

  // fold hides each run of folded lines behind a button that says how many there are and shows
  // them again, and returns what shows them all and what folds them all again. The page holds the
  // whole file, which is what ran; folding only chooses what shows.
  const fold = (lines, folded) => {
    const runs = [];
    let run = [];
    const close = () => {
      if (run.length === 0) return;
      const hidden = run;
      run = [];
      const indent = /^\s*/.exec(hidden.find((line) => line.textContent.trim())?.textContent || "")[0];
      const mark = el("span", "ln fold-mark");
      const open = el("button", "unfold", `\u22ef ${hidden.length} ${hidden.length === 1 ? "line" : "lines"}`);
      open.type = "button";
      open.setAttribute("aria-label", `Show ${hidden.length} ${hidden.length === 1 ? "line" : "lines"}`);
      const show = (on) => {
        for (const line of hidden) line.classList.toggle("hid", !on);
        mark.classList.toggle("hid", on);
      };
      runs.push(show);
      open.addEventListener("click", () => {
        show(true);
        // The button is gone, so focus goes to what it showed, not back to the top of the page.
        hidden[0].tabIndex = -1;
        hidden[0].focus({ preventScroll: true });
      });
      mark.append(indent, open);
      hidden[0].before(mark);
      show(false);
    };
    lines.forEach((line, i) => (folded.has(i + 1) ? run.push(line) : close()));
    close();
    return {
      unfold: () => runs.forEach((show) => show(true)),
      fold: () => runs.forEach((show) => show(false)),
    };
  };

  // wrapLines puts each line of an editor's code in a span of its own, coloured, and returns the
  // spans, so a request can light up the lines that answered it.
  const wrapLines = (code, rule) => {
    const { added, folded } = markedLines(code);
    const lines = code.textContent.split("\n");
    code.textContent = "";
    const wrapped = lines.map((text, i) => {
      const line = el("span", added.has(i + 1) ? "ln add" : "ln");
      if (text) line.append(paint(text, rule));
      else line.textContent = " ";
      code.append(line);
      return line;
    });
    if (folded.size > 0) {
      folds.set(code, fold(wrapped, folded));
      // Folded, the file fits: the panel's cap is for the whole file a reader without the script sees.
      code.parentElement.classList.add("fit");
    }
    return wrapped;
  };

  const ruleFor = (editor) => {
    const name = editor.querySelector("figcaption")?.textContent.trim() || "";
    if (/\.ya?ml$/.test(name)) return RULES.yaml;
    if (/\.json$/.test(name)) return RULES.json;
    return RULES.jsonnet;
  };

  const editorLines = new Map();
  for (const editor of document.querySelectorAll(".editor")) {
    const code = editor.querySelector("pre > code");
    if (!code) continue;
    const lines = wrapLines(code, ruleFor(editor));
    editorLines.set(editor, lines);
    // A file taller than its panel opens at the agent's lines, not at its top.
    const pre = code.parentElement;
    const first = lines.find((line) => line.classList.contains("add"));
    if (first && pre.scrollHeight > pre.clientHeight) pre.scrollTop = first.offsetTop - pre.clientHeight / 3;
  }

  // lineSet reads "6-8,10" as the line numbers 6, 7, 8 and 10.
  const lineSet = (spec) => {
    const on = new Set();
    for (const part of spec.split(",")) {
      const [from, to = from] = part.split("-").map(Number);
      for (let n = from; n <= to; n++) on.add(n);
    }
    return on;
  };

  const setUp = (term) => {
    const blocks = [...term.querySelectorAll(":scope > pre[data-pane]")];
    if (blocks.length === 0) return;
    const editor = term.closest("[data-demo]")?.querySelector(".editor");
    const lines = editorLines.get(editor) || [];

    // Each step is a command to type or a line it printed, in the terminal it ran in. The focus is
    // one entry of the block's data-focus per command, in order, and the wait one entry of its
    // data-wait: the milliseconds the route delays that answer, so the terminal waits as long as
    // liar did. A printed line the page wraps in <span class="fold"> is folded: the block keeps
    // what ran, and the fold keeps a long transcript to the lines that tell its story.
    const steps = blocks.flatMap((block) => {
      const focus = (block.dataset.focus || "").split(" ").filter(Boolean);
      const waits = (block.dataset.wait || "").split(" ").filter(Boolean).map(Number);
      const { folded } = markedLines(block.querySelector("code") || block);
      let next = 0;
      return block.textContent.split("\n").map((text, i) => {
        if (!text.startsWith("$ ")) return { pane: block.dataset.pane, out: text, fold: folded.has(i + 1) };
        const n = next++;
        return { pane: block.dataset.pane, cmd: text.slice(2), focus: focus[n], wait: waits[n] || 0 };
      });
    });

    const bar = el("div", "term-bar");
    const dots = el("span", "dots");
    dots.append(el("i"), el("i"), el("i"));
    const replay = el("button", "replay", "Replay");
    replay.type = "button";
    replay.hidden = true;
    replay.setAttribute("aria-label", "Replay the terminal");
    // The panes are hidden from a screen reader, so the fold marks in them are for a pointer; this
    // one button in the bar shows every folded line, for a keyboard too.
    const all = el("button", "replay all", "All lines");
    all.type = "button";
    all.setAttribute("aria-label", "Show all lines");
    all.hidden = true;
    bar.append(dots, el("span", "title", "terminal"), all, replay);

    // The panes are what the eye sees; the blocks stay in the page, out of sight, for a screen
    // reader, which reads them whole instead of a character at a time.
    const view = el("div", "panes");
    view.setAttribute("aria-hidden", "true");
    const bodies = {};
    for (const name of new Set(steps.map((s) => s.pane))) {
      const pane = el("div", "pane");
      bodies[name] = el("div", "pane-body");
      pane.append(el("span", "pane-label", name), bodies[name]);
      view.append(pane);
    }
    for (const block of blocks) block.classList.add("vh");
    const what = term.querySelector(":scope > .what");
    term.prepend(bar, ...(what ? [what] : []), view);

    const focus = (spec) => {
      if (!editor) return;
      const on = spec ? lineSet(spec) : null;
      editor.classList.toggle("focusing", Boolean(on));
      lines.forEach((line, i) => line.classList.toggle("on", Boolean(on && on.has(i + 1))));
    };

    // held maps each fold mark in the panes to the lines it hides, and shown each mark taken out to
    // the lines it showed, so that liar:fold can put it back.
    const held = new Map();
    const shown = new Map();
    const unfold = (mark) => {
      mark.replaceWith(...held.get(mark));
      shown.set(mark, held.get(mark));
      held.delete(mark);
      all.hidden = held.size === 0;
    };
    folds.set(term, {
      unfold: () => [...held.keys()].forEach(unfold),
      fold: () => {
        for (const [mark, lines] of shown) {
          lines[0].before(mark);
          for (const line of lines) line.remove();
          held.set(mark, lines);
        }
        shown.clear();
        all.hidden = held.size === 0;
      },
    });
    all.addEventListener("click", () => {
      [...held.keys()].forEach(unfold);
      term.tabIndex = -1;
      term.focus({ preventScroll: true });
    });

    const clear = () => {
      for (const body of Object.values(bodies)) body.textContent = "";
      held.clear();
      shown.clear();
      all.hidden = true;
      focus(null);
    };

    const printLine = (body, text, folded) => {
      const line = el("span", "out");
      line.append(paintOutput(text));
      if (!folded) {
        body.append(line);
        return line;
      }
      // A run of folded lines shares one mark, which is the pane's last line while the run lasts.
      let mark = body.lastElementChild;
      if (!held.has(mark)) {
        mark = el("span", "out fold-mark");
        const open = el("button", "unfold");
        open.type = "button";
        open.tabIndex = -1;
        open.addEventListener("click", () => unfold(mark));
        mark.append(open);
        body.append(mark);
        held.set(mark, []);
        all.hidden = false;
      }
      const lines = held.get(mark);
      lines.push(line);
      mark.firstChild.textContent = `\u22ef ${lines.length} ${lines.length === 1 ? "line" : "lines"}`;
      return line;
    };

    const typedLine = (body) => {
      const line = el("span", "out");
      const text = document.createTextNode("");
      line.append(el("span", "p", "$ "), text);
      body.append(line);
      return { line, text };
    };

    const showAll = () => {
      clear();
      for (const s of steps) {
        if (s.cmd !== undefined) typedLine(bodies[s.pane]).text.data = s.cmd;
        else printLine(bodies[s.pane], s.out, s.fold);
      }
    };

    showAll();
    if (still) return;

    // A terminal marked data-hold, as the talk's are, does not start when it comes into view: it
    // waits, empty, until its Play button or a liar:play event starts it, so a presenter chooses
    // the moment. data-hold says which it is now, "waiting" or "done", for the talk's script to read.
    const hold = "hold" in term.dataset;
    if (hold) term.dataset.hold = "waiting";

    // One button skips the typing and then replays it. It stays in place, so it keeps its focus.
    let typing = false;
    const setTyping = (on) => {
      typing = on;
      replay.textContent = on ? "Skip" : "Replay";
      replay.setAttribute("aria-label", on ? "Skip the typing" : "Replay the terminal");
      replay.hidden = false;
    };

    // A newer run, or a skip, ends this one, so each wait checks for it before it goes on.
    let run = 0;
    const play = async () => {
      if (hold) term.dataset.hold = "done";
      const me = ++run;
      clear();
      setTyping(true);
      for (const s of steps) {
        if (me !== run) return;
        const body = bodies[s.pane];
        if (s.cmd === undefined) {
          printLine(body, s.out, s.fold);
          if (!s.fold) await sleep(70);
          continue;
        }
        await sleep(300);
        if (me !== run) return;
        const { line, text } = typedLine(body);
        const cursor = el("span", "cursor");
        line.append(cursor);
        // A long command types faster, so none takes much more than a second.
        const pace = Math.max(6, Math.min(28, 900 / s.cmd.length));
        for (const ch of s.cmd) {
          if (me !== run) return;
          text.data += ch;
          await sleep(pace);
        }
        await sleep(220);
        if (me !== run) return;
        cursor.remove();
        if (s.focus) focus(s.focus);
        // While the answer is delayed, the cursor waits on the next line, as a terminal's does.
        if (s.wait) {
          const pending = el("span", "out");
          pending.append(el("span", "cursor"));
          body.append(pending);
          await sleep(s.wait);
          pending.remove();
          if (me !== run) return;
        }
        await sleep(160);
      }
      if (me !== run) return;
      setTyping(false);
      await sleep(1400);
      if (me === run) focus(null);
    };
    replay.addEventListener("click", () => {
      if (!typing) return play();
      run++;
      showAll();
      setTyping(false);
    });

    // Filled, measured and cleared in one go, so the browser never paints the full text. The panes
    // keep the height of the whole transcript from the start: if they grew while the page scrolled
    // to a section, the jump would stop short of it.
    const reserve = () => {
      showAll();
      for (const body of Object.values(bodies)) {
        body.style.minHeight = "";
        body.style.minHeight = `${body.offsetHeight}px`;
      }
      clear();
    };
    reserve();

    // A terminal starts as soon as its top is a fifth of the way up the screen, so a reader who
    // scrolls on still sees it typing, not empty; one on a tab not yet chosen starts when the
    // reader chooses it. That one has no size until then, so each is measured again as it starts.
    const watch = new IntersectionObserver(
      (entries) => {
        if (!entries.some((e) => e.isIntersecting)) return;
        watch.disconnect();
        reserve();
        if (term.dataset.hold !== "waiting") return play();
        replay.textContent = "Play";
        replay.setAttribute("aria-label", "Play the terminal");
        replay.hidden = false;
      },
      { rootMargin: "0px 0px -20% 0px" },
    );
    watch.observe(term);
    term.addEventListener("liar:play", () => {
      if (term.dataset.hold !== "waiting") return;
      watch.disconnect();
      reserve();
      play();
    });
  };

  if (!("IntersectionObserver" in window)) {
    for (const r of document.querySelectorAll(".reveal")) r.classList.add("seen");
    return;
  }

  for (const term of document.querySelectorAll(".term")) setUp(term);

  const reveal = new IntersectionObserver(
    (entries) => {
      for (const e of entries) {
        if (!e.isIntersecting) continue;
        e.target.classList.add("seen");
        reveal.unobserve(e.target);
      }
    },
    { rootMargin: "0px 0px -8% 0px" },
  );
  for (const r of document.querySelectorAll(".reveal")) reveal.observe(r);

  const rail = document.querySelector(".agent-steps");
  if (rail) {
    const items = [...rail.querySelectorAll("li[data-step]")];
    const light = (step) => items.forEach((li) => li.classList.toggle("on", li.dataset.step === step));
    rail.classList.add("tracking");
    light("1");
    const middle = new IntersectionObserver(
      (entries) => {
        for (const e of entries) if (e.isIntersecting) light(e.target.dataset.step);
      },
      { rootMargin: "-45% 0px -45% 0px" },
    );
    for (const part of document.querySelectorAll(".agent-demo [data-step]")) middle.observe(part);
  }

  // The integrations in the hero are checkboxes, which work without this. The script adds one button
  // that swaps them all for mocks, or undoes that once all are mocks, and says the count after each
  // change. The count the page shows is CSS text, which a screen reader is not told has changed.
  const system = document.querySelector(".envs");
  const all = system && system.querySelector(".swap-all");
  if (all) {
    const boxes = [...system.querySelectorAll('.dep input[type="checkbox"]')];
    const label = () => {
      all.textContent = boxes.every((b) => b.checked) ? "Undo all" : "Swap all for mocks";
    };
    // Not part of label, which also runs on load, when nothing has changed.
    const announce = () => {
      const on = boxes.filter((b) => b.checked).length;
      said.textContent =
        on === boxes.length
          ? `All integrations mocked. ${system.querySelector(".tally-done").textContent}`
          : `${on} of ${boxes.length} integrations mocked`;
    };
    for (const box of boxes)
      box.addEventListener("change", () => {
        label();
        announce();
      });
    all.addEventListener("click", () => {
      const to = !boxes.every((b) => b.checked);
      // Turned together, the cards go one after another round the app; one click turns one at once.
      system.classList.add("cascade");
      for (const box of boxes) box.checked = to;
      label();
      announce();
      setTimeout(() => system.classList.remove("cascade"), 900);
    });
    label();
    all.hidden = false;

    // inTurn mocks the rest one at a time, in a random order, slowly enough to follow, and says the
    // count once, at the end. A newer run, or the reader's own swap, ends one that is going.
    let turn = 0;
    let going = false;
    const inTurn = async () => {
      const me = ++turn;
      const order = boxes.filter((b) => !b.checked);
      for (let i = order.length - 1; i > 0; i--) {
        const j = Math.floor(Math.random() * (i + 1));
        [order[i], order[j]] = [order[j], order[i]];
      }
      going = true;
      for (const box of order) {
        if (me !== turn) return;
        box.checked = true;
        label();
        await sleep(900);
      }
      if (me !== turn) return;
      going = false;
      announce();
    };
    const mine = (e) => {
      if (!e.isTrusted) return;
      turn++;
      going = false;
    };
    for (const box of boxes) box.addEventListener("change", mine);
    all.addEventListener("click", mine);

    // The talk starts a run with liar:swap. One sent while it goes, or under reduced motion, mocks
    // the rest at once.
    system.addEventListener("liar:swap", () => {
      if (!still && !going) return inTurn();
      turn++;
      going = false;
      for (const box of boxes) box.checked = true;
      label();
      announce();
    });

    // A reader who looks at the app and tries no swap still sees what one does: once the app has
    // been in view for a few seconds untouched, the script runs inTurn. The reader's own first swap
    // stops it, scrolling away before it starts restarts the wait, and a reader who asks for less
    // motion gets no change they did not make. In the talk, which marks the integrations
    // data-manual, the presenter starts it: one started for them would step on what they are saying.
    const app = system.querySelector(".sut");
    if (!still && app && !("manual" in system.dataset)) {
      let touched = false;
      const touch = (e) => {
        if (e.isTrusted) touched = true;
      };
      for (const box of boxes) box.addEventListener("change", touch);
      all.addEventListener("click", touch);
      let wait;
      const idle = new IntersectionObserver(
        (entries) => {
          clearTimeout(wait);
          if (touched) return idle.disconnect();
          if (!entries.some((e) => e.isIntersecting)) return;
          wait = setTimeout(() => {
            idle.disconnect();
            if (touched || boxes.some((b) => b.checked)) return;
            inTurn();
          }, 4000);
        },
        { threshold: 0.9 },
      );
      idle.observe(app);
    }
  }
})();
