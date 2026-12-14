// Runs before paint as a same-origin script, including under the Core dashboard CSP.
(function () {
  var mode = 'system';
  var preset = 'classic';
  try {
    var saved = localStorage.getItem('agentdock-theme-mode');
    if (saved === 'light' || saved === 'dark') mode = saved;
    preset = localStorage.getItem('agentdock-theme-preset') || preset;
  } catch (error) {}
  var dark = mode === 'dark' || (mode === 'system' && window.matchMedia('(prefers-color-scheme: dark)').matches);
  document.documentElement.classList.toggle('dark', dark);
  document.documentElement.dataset.themePreset = preset;
  document.querySelector('meta[name=color-scheme]').setAttribute('content', dark ? 'dark' : 'light');
})();
