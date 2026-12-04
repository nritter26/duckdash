(function () {
  'use strict';

  var DEFAULT_REFRESH_MS = 5000;
  var dash = document.getElementById('dash');
  var refreshMS = DEFAULT_REFRESH_MS;
  if (dash) {
    var refreshAttr = parseInt(dash.getAttribute('data-refresh'), 10);
    if (!isNaN(refreshAttr) && refreshAttr >= 1000) {
      refreshMS = refreshAttr;
    }
  }

  if (dash) {
    initDashboard();
  }
  initAlerts();

  function initDashboard() {
    var statusText = document.getElementById('link-status');
    var statusDot = document.getElementById('link-dot');
    var expandBtn = document.getElementById('expand-all');
    var refreshBtn = document.getElementById('refresh-btn');
    var ws = null;
    var retryTimer = null;
    var pollTimer = null;
    var everOpen = false;
    var savedOpen = null;
    var closing = false;
    var wsSearch = window.location.search;

    function setStatus(text, cls) {
      if (statusText) {
        statusText.textContent = text;
      }
      if (statusDot) {
        statusDot.className = 'link-dot ' + (cls || '');
      }
    }

    function saveOpenState() {
      var state = {};
      var nodes = dash.getElementsByTagName('details');
      for (var i = 0; i < nodes.length; i++) {
        var id = nodes[i].getAttribute('data-sec');
        if (id) {
          state[id] = nodes[i].open ? 1 : 0;
        }
      }
      return state;
    }

    function restoreOpenState(state) {
      if (!state) {
        return;
      }
      var nodes = dash.getElementsByTagName('details');
      for (var i = 0; i < nodes.length; i++) {
        var id = nodes[i].getAttribute('data-sec');
        if (id && state.hasOwnProperty(id)) {
          nodes[i].open = !!state[id];
        }
      }
    }

    function formQuery() {
      var form = document.getElementById('filters');
      if (!form) {
        return '';
      }
      var parts = [];
      var selects = form.getElementsByTagName('select');
      for (var i = 0; i < selects.length; i++) {
        var name = selects[i].name;
        var value = selects[i].value;
        if (name && value) {
          parts.push(encodeURIComponent(name) + '=' + encodeURIComponent(value));
        }
      }
      return parts.length ? '?' + parts.join('&') : '';
    }

    function syncURL() {
      var next = formQuery();
      if (next === window.location.search) {
        return;
      }
      try {
        window.history.replaceState(null, '', '/' + next);
      } catch (err) {
        /* ignore */
      }
      if (wsSearch !== next) {
        reconnect();
      }
    }

    function reconnect() {
      var old = ws;
      ws = null;
      wsSearch = window.location.search;
      if (old) {
        try {
          old.close();
        } catch (err) {
          /* ignore */
        }
      }
      stopPolling();
      connect();
    }

    function fetchFragment() {
      if (window.htmx) {
        htmx.ajax('GET', '/fragment' + window.location.search, {
          target: '#dash',
          swap: 'innerHTML'
        });
        return;
      }
      var xhr = new XMLHttpRequest();
      xhr.open('GET', '/fragment' + window.location.search, true);
      xhr.onreadystatechange = function () {
        if (xhr.readyState !== 4) {
          return;
        }
        if (xhr.status === 200) {
          var state = saveOpenState();
          dash.innerHTML = xhr.responseText;
          restoreOpenState(state);
          setStatus('POLLING', 'poll');
        } else {
          setStatus('OFFLINE', 'off');
        }
      };
      xhr.send();
    }

    function startPolling() {
      if (pollTimer) {
        return;
      }
      setStatus('POLLING', 'poll');
      pollTimer = window.setInterval(fetchFragment, refreshMS);
      if (everOpen) {
        fetchFragment();
      }
    }

    function stopPolling() {
      if (pollTimer) {
        window.clearInterval(pollTimer);
        pollTimer = null;
      }
    }

    function scheduleRetry() {
      if (retryTimer || closing) {
        return;
      }
      retryTimer = window.setTimeout(function () {
        retryTimer = null;
        connect();
      }, 15000);
    }

    function connect() {
      if (closing || (ws && (ws.readyState === 0 || ws.readyState === 1))) {
        return;
      }
      var protocol = window.location.protocol === 'https:' ? 'wss://' : 'ws://';
      var socket;
      try {
        socket = new WebSocket(protocol + window.location.host + '/ws' + window.location.search);
      } catch (err) {
        startPolling();
        scheduleRetry();
        return;
      }
      ws = socket;
      wsSearch = window.location.search;

      socket.onopen = function () {
        if (ws !== socket) {
          return;
        }
        everOpen = true;
        stopPolling();
        setStatus('LIVE', 'live');
      };

      socket.onmessage = function (event) {
        if (ws !== socket || !event.data) {
          return;
        }
        var state = saveOpenState();
        dash.innerHTML = event.data;
        restoreOpenState(state);
        setStatus('LIVE', 'live');
      };

      socket.onerror = function () {
        try {
          socket.close();
        } catch (err) {
          /* ignore */
        }
      };

      socket.onclose = function () {
        if (ws !== socket) {
          return;
        }
        ws = null;
        if (!closing) {
          startPolling();
          scheduleRetry();
        }
      };
    }

    var linkingTimer = window.setTimeout(function () {
      if (!everOpen) {
        startPolling();
      }
    }, 8000);

    if (window.htmx) {
      document.body.addEventListener('htmx:beforeSwap', function () {
        savedOpen = saveOpenState();
      });
      document.body.addEventListener('htmx:afterSwap', function () {
        restoreOpenState(savedOpen);
        savedOpen = null;
        syncURL();
        if (!ws || ws.readyState !== 1) {
          setStatus('POLLING', 'poll');
        }
      });
      document.body.addEventListener('htmx:responseError', function () {
        setStatus('OFFLINE', 'off');
      });
      document.body.addEventListener('htmx:sendError', function () {
        setStatus('OFFLINE', 'off');
      });
    }

    if (refreshBtn) {
      if (window.htmx) {
        refreshBtn.setAttribute('hx-get', '/fragment?force=1');
        refreshBtn.setAttribute('hx-target', '#dash');
        refreshBtn.setAttribute('hx-swap', 'innerHTML');
        refreshBtn.setAttribute('hx-include', '#filters');
        htmx.process(refreshBtn);
      } else {
        refreshBtn.onclick = function () {
          fetchFragment();
        };
      }
    }

    if (expandBtn) {
      expandBtn.onclick = function () {
        var nodes = dash.getElementsByTagName('details');
        var anyClosed = false;
        for (var i = 0; i < nodes.length; i++) {
          if (!nodes[i].open) {
            anyClosed = true;
            break;
          }
        }
        for (var j = 0; j < nodes.length; j++) {
          nodes[j].open = anyClosed;
        }
        expandBtn.textContent = anyClosed ? 'FOLD' : 'ALL';
      };
    }

    var form = document.getElementById('filters');
    if (form) {
      var selects = form.getElementsByTagName('select');
      for (var i = 0; i < selects.length; i++) {
        selects[i].addEventListener('change', function () {
          if (window.htmx) {
            htmx.trigger(form, 'submit');
          } else {
            form.submit();
          }
        });
      }
    }

    document.addEventListener('visibilitychange', function () {
      if (!document.hidden && (!ws || ws.readyState > 1)) {
        connect();
      }
    });

    window.addEventListener('beforeunload', function () {
      closing = true;
      window.clearTimeout(linkingTimer);
      if (retryTimer) {
        window.clearTimeout(retryTimer);
      }
      stopPolling();
      if (ws) {
        try {
          ws.close();
        } catch (err) {
          /* ignore */
        }
      }
    });

    connect();
  }

  function initAlerts() {
    var alertsEl = document.getElementById('alerts');
    if (!alertsEl) {
      return;
    }

    var alertStatusEl = document.getElementById('alert-status');
    var alertCountEl = document.getElementById('alert-count');
    var audioBtn = document.getElementById('audio-unlock');
    var audioStateEl = document.getElementById('audio-state');
    var audioEl = document.getElementById('alert-audio');
    var eventSource = null;
    var alertPollTimer = null;
    var audioUnlocked = false;
    var audioPlaying = false;
    var audioQueue = [];
    var audioQueued = {};
    var audioSeen = {};
    var SILENCE_URL = '/static/silence.wav';
    var FALLBACK_POLL_MS = 5000;

    function hasClass(el, cls) {
      if (!el || !el.className) {
        return false;
      }
      return (' ' + el.className + ' ').indexOf(' ' + cls + ' ') !== -1;
    }

    function setAlertStatus(text, cls) {
      if (alertStatusEl) {
        alertStatusEl.textContent = text;
        alertStatusEl.className = 'alert-status ' + (cls || '');
      }
    }

    function updateAlertCount() {
      if (!alertCountEl) {
        return;
      }
      var items = alertsEl.getElementsByTagName('li');
      var count = 0;
      for (var i = 0; i < items.length; i++) {
        if (!hasClass(items[i], 'alert-empty')) {
          count++;
        }
      }
      alertCountEl.textContent = String(count);
    }

    function refreshAudioLabel() {
      if (!audioStateEl) {
        return;
      }
      if (!audioUnlocked) {
        audioStateEl.textContent = 'LOCKED';
      } else if (audioPlaying) {
        audioStateEl.textContent = 'PLAYING';
      } else if (audioQueue.length) {
        audioStateEl.textContent = 'QUEUED';
      } else {
        audioStateEl.textContent = 'READY';
      }
      if (audioBtn) {
        audioBtn.className = audioUnlocked ? 'audio-unlock on' : 'audio-unlock';
      }
    }

    function parseJSON(raw) {
      if (!raw) {
        return null;
      }
      try {
        return JSON.parse(raw);
      } catch (err) {
        return null;
      }
    }

    function resolvedTitle(title) {
      return String(title || '').toUpperCase().indexOf('RESOLVED') !== -1;
    }

    function alertClass(n) {
      var cls = 'alert';
      var priority = parseInt(n.priority, 10);
      if (isNaN(priority)) {
        priority = 3;
      }
      if (resolvedTitle(n.title)) {
        cls += ' resolved';
      } else if (priority >= 4) {
        cls += ' critical';
      }
      if (priority >= 5) {
        cls += ' prio-5';
      } else if (priority === 4) {
        cls += ' prio-4';
      }
      return cls;
    }

    function categoryLabel(category) {
      var label = String(category || '').toUpperCase();
      return label || 'CUSTOM';
    }

    function priorityLabel(priority) {
      var p = parseInt(priority, 10);
      if (isNaN(p)) {
        p = 3;
      }
      if (p < 1) {
        p = 1;
      }
      if (p > 5) {
        p = 5;
      }
      return 'P' + p;
    }

    function pad2(n) {
      return n < 10 ? '0' + n : String(n);
    }

    function timeLabel(timestamp) {
      if (!timestamp) {
        return '--:--';
      }
      var raw = String(timestamp);
      var match = /T(\d{2}:\d{2})/.exec(raw);
      if (match) {
        return match[1];
      }
      var date = new Date(raw);
      if (!isNaN(date.getTime())) {
        return pad2(date.getHours()) + ':' + pad2(date.getMinutes());
      }
      return '--:--';
    }

    function makeEl(tag, className, text) {
      var el = document.createElement(tag);
      if (className) {
        el.className = className;
      }
      if (text !== undefined && text !== null) {
        el.textContent = text;
      }
      return el;
    }

    function findByClass(root, cls) {
      var nodes = root.getElementsByTagName('*');
      for (var i = 0; i < nodes.length; i++) {
        if (hasClass(nodes[i], cls)) {
          return nodes[i];
        }
      }
      return null;
    }

    function buildAlertItem(n) {
      var li = document.createElement('li');
      li.className = alertClass(n);
      li.setAttribute('data-id', n.id || '');
      li.setAttribute('data-audio', n.audio_url || '');

      var top = makeEl('div', 'alert-top');
      top.appendChild(makeEl('span', 'alert-cat', categoryLabel(n.category)));
      top.appendChild(makeEl('span', 'alert-prio', priorityLabel(n.priority)));
      top.appendChild(makeEl('span', 'alert-time', timeLabel(n.timestamp)));
      li.appendChild(top);

      li.appendChild(makeEl('div', 'alert-title', n.title || 'Notification'));
      if (n.message) {
        li.appendChild(makeEl('div', 'alert-msg', n.message));
      }

      var actions = makeEl('div', 'alert-actions');
      actions.appendChild(makeEl('span', 'alert-audio-state', n.audio_url ? 'AUDIO READY' : 'NO AUDIO'));
      var play = makeEl('button', 'alert-play', 'PLAY');
      play.setAttribute('type', 'button');
      play.setAttribute('data-audio-url', n.audio_url || '');
      if (!n.audio_url) {
        play.style.display = 'none';
      }
      actions.appendChild(play);
      li.appendChild(actions);

      return li;
    }

    function findAlertById(id) {
      if (!id) {
        return null;
      }
      var items = alertsEl.getElementsByTagName('li');
      for (var i = 0; i < items.length; i++) {
        if (items[i].getAttribute('data-id') === id) {
          return items[i];
        }
      }
      return null;
    }

    function removeEmptyState() {
      var items = alertsEl.getElementsByTagName('li');
      for (var i = items.length - 1; i >= 0; i--) {
        if (hasClass(items[i], 'alert-empty')) {
          alertsEl.removeChild(items[i]);
        }
      }
    }

    function updateAlertAudio(id, url) {
      if (!url) {
        return;
      }
      var items = alertsEl.getElementsByTagName('li');
      for (var i = 0; i < items.length; i++) {
        if (items[i].getAttribute('data-id') !== id) {
          continue;
        }
        items[i].setAttribute('data-audio', url);
        var state = findByClass(items[i], 'alert-audio-state');
        if (state) {
          state.textContent = 'AUDIO READY';
        }
        var play = findByClass(items[i], 'alert-play');
        if (play) {
          play.setAttribute('data-audio-url', url);
          play.removeAttribute('hidden');
          play.style.display = '';
        }
      }
    }

    function renderSnapshot(list) {
      var scrollTop = alertsEl.scrollTop;
      while (alertsEl.firstChild) {
        alertsEl.removeChild(alertsEl.firstChild);
      }
      if (!list || !list.length) {
        alertsEl.appendChild(makeEl('li', 'alert-empty', 'NO ALERTS · LISTENING FOR NTFY'));
      } else {
        var fragment = document.createDocumentFragment();
        for (var i = 0; i < list.length; i++) {
          fragment.appendChild(buildAlertItem(list[i]));
        }
        alertsEl.appendChild(fragment);
      }
      alertsEl.scrollTop = scrollTop;
      updateAlertCount();
    }

    function upsertNotification(n) {
      if (!n || !n.id) {
        return;
      }
      var existing = findAlertById(n.id);
      var item = buildAlertItem(n);
      if (existing) {
        alertsEl.replaceChild(item, existing);
        updateAlertCount();
        return;
      }
      removeEmptyState();
      if (alertsEl.firstChild) {
        alertsEl.insertBefore(item, alertsEl.firstChild);
      } else {
        alertsEl.appendChild(item);
      }
      updateAlertCount();
    }

    function enqueueAudio(url, once) {
      if (!url) {
        return;
      }
      if (once && audioSeen[url]) {
        return;
      }
      if (audioQueued[url]) {
        return;
      }
      if (once) {
        audioSeen[url] = true;
      }
      audioQueued[url] = true;
      audioQueue.push(url);
      if (audioUnlocked) {
        playNextAudio();
      } else {
        refreshAudioLabel();
      }
    }

    function onAudioEnded() {
      if (!audioUnlocked) {
        audioUnlocked = true;
        refreshAudioLabel();
        playNextAudio();
        return;
      }
      audioPlaying = false;
      refreshAudioLabel();
      playNextAudio();
    }

    function onAudioError() {
      var wasPlaying = audioPlaying;
      audioPlaying = false;
      if (!audioUnlocked) {
        if (audioStateEl) {
          audioStateEl.textContent = 'TAP AGAIN';
        }
        return;
      }
      if (wasPlaying) {
        playNextAudio();
      }
      refreshAudioLabel();
    }

    function playNextAudio() {
      if (!audioEl || !audioUnlocked || audioPlaying) {
        return;
      }
      var url = null;
      while (audioQueue.length) {
        url = audioQueue.shift();
        if (url) {
          delete audioQueued[url];
          break;
        }
        url = null;
      }
      if (!url) {
        refreshAudioLabel();
        return;
      }
      audioPlaying = true;
      audioEl.onended = onAudioEnded;
      audioEl.onerror = onAudioError;
      audioEl.src = url;
      refreshAudioLabel();
      try {
        var result = audioEl.play();
        if (result && typeof result.then === 'function') {
          result.then(function () {}, function () {
            audioPlaying = false;
            refreshAudioLabel();
            window.setTimeout(playNextAudio, 400);
          });
        }
      } catch (err) {
        audioPlaying = false;
        refreshAudioLabel();
        window.setTimeout(playNextAudio, 400);
      }
    }

    function unlockAudio() {
      if (!audioEl) {
        return;
      }
      if (audioUnlocked) {
        playNextAudio();
        return;
      }
      if (audioStateEl) {
        audioStateEl.textContent = 'UNLOCKING';
      }
      audioEl.onended = onAudioEnded;
      audioEl.onerror = onAudioError;
      audioEl.src = SILENCE_URL;
      try {
        var result = audioEl.play();
        if (result && typeof result.then === 'function') {
          result.then(function () {}, function () {
            if (!audioUnlocked && audioStateEl) {
              audioStateEl.textContent = 'TAP AGAIN';
            }
          });
        }
      } catch (err) {
        if (audioStateEl) {
          audioStateEl.textContent = 'TAP AGAIN';
        }
      }
    }

    function fetchAlertsFallback() {
      var xhr = new XMLHttpRequest();
      xhr.open('GET', '/api/notifications', true);
      xhr.onreadystatechange = function () {
        if (xhr.readyState !== 4) {
          return;
        }
        if (xhr.status !== 200) {
          setAlertStatus('OFFLINE', 'off');
          return;
        }
        var list = parseJSON(xhr.responseText);
        if (!list || typeof list.length !== 'number') {
          setAlertStatus('OFFLINE', 'off');
          return;
        }
        renderSnapshot(list);
        setAlertStatus('POLLING', 'polling');
      };
      xhr.send();
    }

    function startAlertPolling() {
      if (alertPollTimer) {
        return;
      }
      setAlertStatus('POLLING', 'polling');
      fetchAlertsFallback();
      alertPollTimer = window.setInterval(fetchAlertsFallback, FALLBACK_POLL_MS);
    }

    function connectEvents() {
      if (typeof window.EventSource === 'undefined') {
        startAlertPolling();
        return;
      }
      var eventsURL = '/events';
      if (alertsEl.getAttribute('data-events')) {
        eventsURL = alertsEl.getAttribute('data-events');
      }
      try {
        eventSource = new EventSource(eventsURL);
      } catch (err) {
        startAlertPolling();
        return;
      }

      eventSource.addEventListener('snapshot', function (event) {
        var list = parseJSON(event.data);
        if (!list || typeof list.length !== 'number') {
          return;
        }
        renderSnapshot(list);
        setAlertStatus('LIVE', 'live');
      });

      eventSource.addEventListener('notification', function (event) {
        var n = parseJSON(event.data);
        if (!n) {
          return;
        }
        upsertNotification(n);
        if (n.audio_url) {
          enqueueAudio(n.audio_url, true);
        }
      });

      eventSource.addEventListener('audio', function (event) {
        var data = parseJSON(event.data);
        if (!data || !data.audio_url) {
          return;
        }
        var ids = data.ids || [];
        for (var i = 0; i < ids.length; i++) {
          updateAlertAudio(ids[i], data.audio_url);
        }
        enqueueAudio(data.audio_url, true);
      });

      eventSource.onopen = function () {
        setAlertStatus('LIVE', 'live');
      };

      eventSource.onerror = function () {
        setAlertStatus('RECONNECTING', 'reconnecting');
      };
    }

    if (audioBtn) {
      audioBtn.onclick = function () {
        unlockAudio();
      };
    }

    alertsEl.onclick = function (event) {
      var node = event.target || event.srcElement;
      while (node && node !== alertsEl) {
        if (node.tagName && String(node.tagName).toLowerCase() === 'button' && hasClass(node, 'alert-play')) {
          var url = node.getAttribute('data-audio-url');
          if (url) {
            enqueueAudio(url, false);
            if (!audioUnlocked) {
              unlockAudio();
            }
          }
          return;
        }
        node = node.parentNode;
      }
    };

    window.addEventListener('beforeunload', function () {
      if (eventSource) {
        try {
          eventSource.close();
        } catch (err) {
          /* ignore */
        }
      }
      if (alertPollTimer) {
        window.clearInterval(alertPollTimer);
      }
    });

    refreshAudioLabel();
    connectEvents();
  }
})();
