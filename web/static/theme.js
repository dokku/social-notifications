// Applies the colour mode chosen in this browser, or the system's, before
// the page is drawn (this script is loaded without defer for that), and
// wires the masthead's light and dark toggle (an icon button, and a text
// button in the phone menu), which stays hidden without JavaScript.
(function () {
  "use strict";
  var KEY = "social-notifications-theme";

  function stored() {
    try {
      return window.localStorage.getItem(KEY);
    } catch (e) {
      return null;
    }
  }

  function preferred() {
    var mode = stored();
    if (mode === "light" || mode === "dark") {
      return mode;
    }
    return window.matchMedia && window.matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light";
  }

  function apply(mode) {
    document.documentElement.setAttribute("data-bs-theme", mode);
    var label = mode === "dark" ? "Switch to light mode" : "Switch to dark mode";
    var buttons = document.querySelectorAll("[data-theme-toggle], [data-theme-switch]");
    for (var i = 0; i < buttons.length; i++) {
      buttons[i].setAttribute("aria-label", label);
      buttons[i].setAttribute("title", label);
    }
    var switches = document.querySelectorAll("[data-theme-switch]");
    for (var j = 0; j < switches.length; j++) {
      switches[j].textContent = label;
    }
  }

  apply(preferred());

  document.addEventListener("DOMContentLoaded", function () {
    apply(document.documentElement.getAttribute("data-bs-theme"));
    var buttons = document.querySelectorAll("[data-theme-toggle], [data-theme-switch]");
    for (var i = 0; i < buttons.length; i++) {
      buttons[i].hidden = false;
      buttons[i].addEventListener("click", function () {
        var next = document.documentElement.getAttribute("data-bs-theme") === "dark" ? "light" : "dark";
        try {
          window.localStorage.setItem(KEY, next);
        } catch (e) {
          // The choice is still applied to this page.
        }
        apply(next);
      });
    }
  });
})();
