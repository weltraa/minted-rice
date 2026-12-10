// Portable settings for Firefox.
// Firefox reads user.js at startup. Edit this file to change a managed choice.

// Smoked glass for Firefox Home in a composited GTK window.
user_pref("toolkit.legacyUserProfileCustomizations.stylesheets", true);
user_pref("browser.newtabpage.activity-stream.newtabWallpapers.enabled", false);
user_pref("browser.newtabpage.activity-stream.logowordmark.alwaysVisible", true);
user_pref("widget.transparent-windows", true);
user_pref("mozilla.widget.use-argb-visuals", true);

// Startup, navigation and desktop UI.
user_pref("browser.startup.page", 3);
user_pref("browser.tabs.loadUILinkInTab", true);
user_pref("browser.toolbars.bookmarks.visibility", "always");
user_pref("sidebar.visibility", "hide-on-close");
user_pref(
  "sidebar.main.tools", "syncedtabs,history,bookmarks,opentabs,passwords"
);
user_pref("browser.ml.linkPreview.collapsed", true);
user_pref("screenshots.browser.component.last-saved-method", "copy");
user_pref(
  "media.videocontrols.picture-in-picture.enable-when-switching-tabs.enabled",
  true)
;

// Network and privacy choices.
user_pref("browser.contentblocking.category", "standard");
user_pref("browser.ipProtection.enabled", true);
user_pref("network.dns.disablePrefetch", true);
user_pref("network.http.speculative-parallel-limit", 0);
user_pref("network.prefetch-next", false);
user_pref("privacy.clearHistory.cache", false);
user_pref("privacy.clearHistory.cookiesAndStorage", false);
user_pref("privacy.clearHistory.formdata", true);
user_pref("privacy.clearOnShutdown_v2.formdata", true);
user_pref("privacy.clearSiteData.cookiesAndStorage", false);
