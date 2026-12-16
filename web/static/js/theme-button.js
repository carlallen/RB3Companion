// The top bar's theme button: each click steps through auto, light, and
// dark. theme.js applies the saved choice on page load.
(function () {
	'use strict';

	var STORAGE_KEY = 'rb3companion-theme';
	var THEMES = ['auto', 'light', 'dark'];
	var LABELS = { auto: 'Auto', light: 'Light', dark: 'Dark' };
	var button = document.getElementById('theme-button');
	var current = savedTheme();

	function savedTheme() {
		try {
			var stored = localStorage.getItem(STORAGE_KEY);
			return stored === 'light' || stored === 'dark' ? stored : 'auto';
		} catch (e) {
			return 'auto';
		}
	}

	function saveTheme(theme) {
		try {
			if (theme === 'auto') {
				localStorage.removeItem(STORAGE_KEY);
			} else {
				localStorage.setItem(STORAGE_KEY, theme);
			}
		} catch (e) {
			// localStorage unavailable - theme still applies for this page view.
		}
	}

	function applyTheme(theme) {
		if (theme === 'auto') {
			document.documentElement.removeAttribute('data-theme');
		} else {
			document.documentElement.setAttribute('data-theme', theme);
		}
	}

	function updateButton(theme) {
		var label = 'Theme: ' + LABELS[theme];
		button.dataset.themeValue = theme; // app.css shows the matching icon
		button.title = label;
		button.setAttribute('aria-label', label);
	}

	button.addEventListener('click', function () {
		current = THEMES[(THEMES.indexOf(current) + 1) % THEMES.length];
		saveTheme(current);
		applyTheme(current);
		updateButton(current);
	});

	updateButton(current);
})();
