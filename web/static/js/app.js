// Everything the pages do beyond links and htmx. Loaded with defer, after htmx.
(function () {
  "use strict";
  var $ = function (sel, root) { return (root || document).querySelector(sel); };
  var $$ = function (sel, root) { return Array.from((root || document).querySelectorAll(sel)); };

  // ---- Colour ----
  // The stylesheet animates between themes, so changing the name is enough.
  function setTheme(name) {
    if (name) document.documentElement.dataset.theme = name;
    else delete document.documentElement.dataset.theme;
  }
  document.addEventListener("change", function (e) {
    if (e.target.matches("#event-search [name=category]")) setTheme(e.target.value.toLowerCase());
  });

  // ---- Dates ----
  // They arrive from the server in UTC. Show them in the viewer's own
  // timezone, and send that timezone with forms that take a date.
  function localDate(d, kind) {
    switch (kind) {
      case "date": return d.toLocaleDateString(undefined, { weekday: "short", month: "short", day: "numeric", year: "numeric" });
      case "day": return String(d.getDate());
      case "month": return d.toLocaleDateString("en", { month: "long" });
      case "month-short": return d.toLocaleDateString("en", { month: "short" });
      case "weekday": return d.toLocaleDateString("en", { weekday: "long" });
      case "time": return d.toLocaleTimeString(undefined, { hour: "numeric", minute: "2-digit", timeZoneName: "short" });
    }
  }
  function localize(root) {
    $$("time[data-local]", root).forEach(function (el) {
      var d = new Date(el.getAttribute("datetime"));
      if (!isNaN(d)) el.textContent = localDate(d, el.dataset.local);
    });
    $$("input[data-utc]", root).forEach(function (el) {
      var d = new Date(el.dataset.utc);
      if (isNaN(d)) return;
      el.value = new Date(d.getTime() - d.getTimezoneOffset() * 60000).toISOString().slice(0, 16);
      el.removeAttribute("data-utc");
    });
    var zone = Intl.DateTimeFormat().resolvedOptions().timeZone;
    if (zone) $$("input[name=tz]", root).forEach(function (el) { el.value = zone; });
  }
  // On page load, and on every fragment htmx swaps in. The parent, because
  // the new element itself may be a <time>.
  htmx.onLoad(function (el) { localize(el.parentNode || el); });

  // ---- Home: the strip of days and the agenda ----
  var agenda = $("#agenda");
  if (agenda) {
    var rows = $$("li", agenda), days = $$(".days li"), pick = $("#pick"), timer;

    // The server laid the strip out in UTC. Lay it out again for here.
    var dayKey = function (d) { return d.getFullYear() + "-" + d.getMonth() + "-" + d.getDate(); };
    var byDay = {};
    rows.forEach(function (row) {
      // Listings without a start time give the day itself: data-day.
      row.day = dayKey(new Date(row.dataset.day ? row.dataset.day + "T12:00" : $("time", row).getAttribute("datetime")));
      (byDay[row.day] = byDay[row.day] || []).push(row);
    });
    days.forEach(function (li, i) {
      var d = new Date();
      d.setHours(12, 0, 0, 0); // noon, so a clock change can't move the day
      d.setDate(d.getDate() + i);
      li.day = dayKey(d);
      var events = byDay[li.day];
      var cell = document.createElement(events ? "a" : "span");
      var mark = document.createElement("small"), number = document.createElement("b");
      mark.textContent = i === 0 || d.getDate() === 1 ? localDate(d, "month-short") : localDate(d, "weekday")[0];
      number.textContent = d.getDate();
      cell.append(mark, number);
      if (events) {
        cell.href = "#" + events[0].id;
        cell.setAttribute("aria-label", localDate(d, "weekday") + " " + d.getDate() + " " + localDate(d, "month") + ": " +
          $("h3", events[0]).textContent + (events.length > 1 ? " and " + (events.length - 1) + " more" : ""));
      }
      li.replaceChildren(cell);
    });

    var select = function (row) {
      if (row === select.row) return;
      select.row = row;
      rows.forEach(function (r) { r.classList.toggle("on", r === row); });
      days.forEach(function (li) {
        if (li.day === row.day && li.firstChild.href) li.firstChild.setAttribute("aria-current", "true");
        else li.firstChild.removeAttribute("aria-current");
      });
      setTheme(row.dataset.theme);
      pick.replaceChildren($("template", row).content.cloneNode(true));
      localize(pick);
      pick.classList.remove("new");
      void pick.offsetWidth; // restarts the animation
      pick.classList.add("new");
    };
    // The first event is already showing, so only mark its day.
    select.row = rows[0];
    days.forEach(function (li) { if (li.day === rows[0].day && li.firstChild.href) li.firstChild.setAttribute("aria-current", "true"); });

    $(".days").addEventListener("click", function (e) {
      var a = e.target.closest("a");
      if (!a) return;
      e.preventDefault();
      var row = byDay[a.parentNode.day][0];
      select(row);
      $("#picked").textContent = "Showing " + $("h3", row).textContent;
      pick.scrollIntoView({ block: "nearest", behavior: matchMedia("(prefers-reduced-motion: reduce)").matches ? "auto" : "smooth" });
    });
    // A short wait, so crossing the list with the mouse doesn't flash colours.
    agenda.addEventListener("pointerover", function (e) {
      var row = e.target.closest("li");
      clearTimeout(timer);
      if (row && e.pointerType === "mouse") timer = setTimeout(select, 90, row);
    });
    agenda.addEventListener("pointerleave", function () { clearTimeout(timer); });
    agenda.addEventListener("focusin", function (e) { if (e.target.matches(":focus-visible")) select(e.target.closest("li")); });
  }

  // ---- The photo you click grows into the one on the event page ----
  document.addEventListener("click", function (e) {
    var link = e.target.closest("[data-photo-link]");
    if (!link) return;
    $$("img").forEach(function (img) { img.style.viewTransitionName = ""; });
    var img = $("img", link) || $("img", link.closest(".pick"));
    if (img) img.style.viewTransitionName = "event-photo";
  });

  // ---- Booking: the number of tickets ----
  function stepped(box) {
    var input = $("input", box), n = Math.round(+input.value), max = +input.max;
    if (!n) return; // being typed
    n = Math.min(Math.max(n, 1), max);
    input.value = n;
    $("[data-by='-1']", box).disabled = n === 1;
    $("[data-by='1']", box).disabled = n === max;
    var total = $("#booking-total");
    total.textContent = box.dataset.totals.split("|")[n - 1];
    total.classList.remove("bump");
    void total.offsetWidth;
    total.classList.add("bump");
  }
  document.addEventListener("input", function (e) {
    var box = e.target.closest("[data-step]");
    if (box) stepped(box);
  });

  // ---- Passwords ----
  function showPassword(btn, show) {
    document.getElementById(btn.dataset.show).type = show ? "text" : "password";
    btn.textContent = show ? "Hide" : "Show";
    btn.setAttribute("aria-label", show ? "Hide password" : "Show password");
  }
  function hint(id, text, kind) {
    var el = document.getElementById(id + "-hint"), input = document.getElementById(id);
    if (el.textContent !== text) el.textContent = text;
    el.className = "hint " + (kind || "");
    if (kind === "bad") input.setAttribute("aria-invalid", "true");
    else input.removeAttribute("aria-invalid");
  }
  // Reports whether both passwords will do. While they are still being typed
  // it says what's missing without calling it a mistake; once done, it does.
  function checkPasswords(done) {
    var a = $("#password").value, b = $("#confirmPassword").value, short = 10 - Array.from(a).length;
    if (short <= 0) hint("password", "Long enough. Avoid names and common words.", "");
    else hint("password", a ? short + " more " + (short === 1 ? "character" : "characters") + " needed" : "At least 10 characters. Three or four unrelated words work well.", done ? "bad" : "");
    if (!b) hint("confirmPassword", done ? "Type your password again" : "", done ? "bad" : "");
    else if (a === b) hint("confirmPassword", "✓ Passwords match", "ok");
    else if (a.startsWith(b) && !done) hint("confirmPassword", "Keep typing");
    else hint("confirmPassword", "Passwords don't match", "bad");
    return short <= 0 && a === b;
  }
  document.addEventListener("input", function (e) {
    if (!e.target.closest("[data-signup]")) return;
    if (/password/i.test(e.target.id)) checkPasswords(false);
    else if (e.target.id) hint(e.target.id, "");
  });
  document.addEventListener("htmx:beforeRequest", function (e) {
    var form = e.detail.elt;
    if (!form.matches("form")) return;
    $$("[data-show]", form).forEach(function (btn) { showPassword(btn, false); });
    if (!form.matches("[data-signup]")) return;
    var email = $("#emailAddress"), name = $("#userName");
    var ok = checkPasswords(true);
    if (name.value.trim().length < 3) { ok = false; hint("userName", "Choose a username of at least 3 characters", "bad"); }
    if (!email.value || !email.checkValidity()) { ok = false; hint("emailAddress", "Enter a full email address, like name@example.com", "bad"); }
    if (!ok) {
      e.preventDefault();
      $("[aria-invalid=true]", form).focus();
    }
  });

  // ---- Buttons ----
  document.addEventListener("click", function (e) {
    var btn = e.target.closest("button");
    if (!btn) return;
    if (btn.dataset.show) showPassword(btn, btn.textContent === "Show");
    if (btn.dataset.by) {
      var input = $("input", btn.parentNode);
      input.value = +input.value + +btn.dataset.by;
      stepped(btn.parentNode);
    }
    if (btn.dataset.copy) { // names the input to copy from
      var from = $(btn.dataset.copy), label = btn.textContent;
      from.select();
      navigator.clipboard.writeText(from.value).then(function () {
        btn.textContent = "Copied";
        setTimeout(function () { btn.textContent = label; }, 2000);
      });
    }
  });

  // An open menu closes when you click elsewhere or press Escape.
  document.addEventListener("click", function (e) {
    $$(".menu[open]").forEach(function (m) { if (!m.contains(e.target)) m.open = false; });
  });
  document.addEventListener("keydown", function (e) {
    var menu = e.key === "Escape" && $(".menu[open]");
    if (menu) { menu.open = false; $("summary", menu).focus(); }
  });

  // htmx drops 5xx replies. The ones marked X-Form-Error are a form with a
  // message in it, so show those.
  document.addEventListener("htmx:beforeSwap", function (e) {
    if (e.detail.xhr.getResponseHeader("X-Form-Error")) e.detail.shouldSwap = true;
  });
})();
