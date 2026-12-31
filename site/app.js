(() => {
  const root = document.documentElement;
  const metaTheme = document.querySelector('meta[name="theme-color"]');
  const stored = localStorage.getItem("alerthush-theme");
  const systemDark = window.matchMedia("(prefers-color-scheme: dark)").matches;
  const initial =
    stored === "light" || stored === "dark" ? stored : systemDark ? "dark" : "light";
  root.setAttribute("data-theme", initial);

  const themeBtn = document.getElementById("theme-toggle");
  const syncTheme = () => {
    const dark = root.getAttribute("data-theme") === "dark";
    if (themeBtn) {
      themeBtn.setAttribute("aria-pressed", dark ? "true" : "false");
      themeBtn.setAttribute("aria-label", dark ? "Switch to light theme" : "Switch to dark theme");
      themeBtn.title = dark ? "Light theme" : "Dark theme";
    }
    if (metaTheme) metaTheme.setAttribute("content", dark ? "#0b1117" : "#f5f3ef");
  };
  syncTheme();
  if (themeBtn) {
    themeBtn.addEventListener("click", () => {
      const next = root.getAttribute("data-theme") === "dark" ? "light" : "dark";
      root.setAttribute("data-theme", next);
      localStorage.setItem("alerthush-theme", next);
      syncTheme();
    });
  }

  const navToggle = document.getElementById("nav-toggle");
  const primaryNav = document.getElementById("primary-nav");
  const closeNav = () => {
    if (!navToggle || !primaryNav) return;
    navToggle.setAttribute("aria-expanded", "false");
    primaryNav.classList.remove("is-open");
  };
  if (navToggle && primaryNav) {
    navToggle.addEventListener("click", () => {
      const open = navToggle.getAttribute("aria-expanded") !== "true";
      navToggle.setAttribute("aria-expanded", String(open));
      primaryNav.classList.toggle("is-open", open);
    });
    primaryNav.querySelectorAll("a").forEach((a) => a.addEventListener("click", closeNav));
    document.addEventListener("keydown", (e) => {
      if (e.key === "Escape") closeNav();
    });
  }

  const lightbox = document.getElementById("demo-lightbox");
  const openers = Array.from(document.querySelectorAll("[data-lightbox-open]"));
  let lastFocus = null;
  const openLightbox = () => {
    if (!lightbox) return;
    lastFocus = document.activeElement;
    lightbox.hidden = false;
    document.body.classList.add("lightbox-open");
    const closeBtn = lightbox.querySelector("[data-lightbox-close]");
    if (closeBtn) closeBtn.focus();
  };
  const closeLightbox = () => {
    if (!lightbox || lightbox.hidden) return;
    lightbox.hidden = true;
    document.body.classList.remove("lightbox-open");
    if (lastFocus && typeof lastFocus.focus === "function") lastFocus.focus();
  };
  openers.forEach((el) => {
    el.addEventListener("click", (e) => {
      e.preventDefault();
      openLightbox();
    });
    el.addEventListener("keydown", (e) => {
      if (e.key === "Enter" || e.key === " ") {
        e.preventDefault();
        openLightbox();
      }
    });
  });
  if (lightbox) {
    lightbox.querySelectorAll("[data-lightbox-close]").forEach((el) => {
      el.addEventListener("click", closeLightbox);
    });
    document.addEventListener("keydown", (e) => {
      if (e.key === "Escape") closeLightbox();
    });
  }

  const tabs = Array.from(document.querySelectorAll("[data-install-tab]"));
  const panels = Array.from(document.querySelectorAll("[data-install-panel]"));
  tabs.forEach((tab) => {
    tab.addEventListener("click", () => {
      const id = tab.getAttribute("data-install-tab");
      tabs.forEach((t) => t.setAttribute("aria-selected", String(t === tab)));
      panels.forEach((p) => {
        p.hidden = p.getAttribute("data-install-panel") !== id;
      });
    });
  });

  document.querySelectorAll("[data-copy]").forEach((btn) => {
    btn.addEventListener("click", async () => {
      const target = document.querySelector(btn.getAttribute("data-copy"));
      if (!target) return;
      const text = target.innerText.trim();
      const live = btn.parentElement && btn.parentElement.querySelector("[data-live]");
      try {
        await navigator.clipboard.writeText(text);
        const prev = btn.textContent;
        btn.textContent = "Copied";
        if (live) live.textContent = "Copied to clipboard";
        setTimeout(() => {
          btn.textContent = prev;
          if (live) live.textContent = "";
        }, 1400);
      } catch {
        btn.textContent = "Select & copy";
        if (live) live.textContent = "Clipboard unavailable — select the code and copy manually";
      }
    });
  });

  const y = document.getElementById("year");
  if (y) y.textContent = String(new Date().getFullYear());
})();
