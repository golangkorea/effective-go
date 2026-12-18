(function () {
  var root = document.documentElement;
  var baseURL = document.body.getAttribute('data-base-url') || '';

  // Theme toggle
  var themeToggle = document.getElementById('theme-toggle');
  if (themeToggle) {
    themeToggle.addEventListener('click', function () {
      var current = root.getAttribute('data-theme');
      if (!current) {
        current = window.matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light';
      }
      var next = current === 'dark' ? 'light' : 'dark';
      root.setAttribute('data-theme', next);
      try {
        localStorage.setItem('theme', next);
      } catch (e) {}
    });
  }

  // Mobile sidebar drawer
  var sidebar = document.getElementById('sidebar');
  var backdrop = document.getElementById('drawer-backdrop');
  var menuToggle = document.getElementById('menu-toggle');
  var menuClose = document.getElementById('menu-close');

  function setDrawerOpen(open) {
    if (!sidebar || !backdrop || !menuToggle) return;
    sidebar.classList.toggle('is-open', open);
    backdrop.hidden = !open;
    menuToggle.setAttribute('aria-expanded', open ? 'true' : 'false');
    if (open && menuClose) {
      menuClose.focus();
    }
  }

  if (menuToggle) {
    menuToggle.addEventListener('click', function () {
      setDrawerOpen(!sidebar.classList.contains('is-open'));
    });
  }
  if (menuClose) {
    menuClose.addEventListener('click', function () {
      setDrawerOpen(false);
    });
  }
  if (backdrop) {
    backdrop.addEventListener('click', function () {
      setDrawerOpen(false);
    });
  }
  if (sidebar) {
    sidebar.addEventListener('click', function (e) {
      if (e.target.closest('a') && window.innerWidth < 1024) {
        setDrawerOpen(false);
      }
    });
  }

  // Reading progress bar
  var progressBar = document.getElementById('reading-progress');
  function updateProgress() {
    if (!progressBar) return;
    var scrollTop = window.scrollY || document.documentElement.scrollTop;
    var docHeight = document.documentElement.scrollHeight - window.innerHeight;
    var ratio = docHeight > 0 ? Math.min(1, Math.max(0, scrollTop / docHeight)) : 0;
    progressBar.style.transform = 'scaleX(' + ratio.toFixed(4) + ')';
  }
  window.addEventListener('scroll', updateProgress, { passive: true });
  updateProgress();

  // TOC scroll-spy
  var tocLinks = Array.prototype.slice.call(document.querySelectorAll('.toc-link'));
  if (tocLinks.length > 0 && 'IntersectionObserver' in window) {
    var linkById = {};
    var targets = [];
    tocLinks.forEach(function (link) {
      var id = link.getAttribute('data-toc-id');
      var el = id ? document.getElementById(id) : null;
      if (el) {
        linkById[id] = link;
        targets.push(el);
      }
    });
    if (targets.length > 0) {
      var observer = new IntersectionObserver(function (entries) {
        entries.forEach(function (entry) {
          if (entry.isIntersecting) {
            tocLinks.forEach(function (l) { l.classList.remove('is-active'); });
            var active = linkById[entry.target.id];
            if (active) active.classList.add('is-active');
          }
        });
      }, { rootMargin: '-76px 0px -70% 0px', threshold: 0 });
      targets.forEach(function (t) { observer.observe(t); });
    }
  }

  // Copy buttons on code blocks
  var preBlocks = document.querySelectorAll('.article-body pre');
  preBlocks.forEach(function (pre) {
    var wrap = document.createElement('div');
    wrap.className = 'code-block-wrap';
    pre.parentNode.insertBefore(wrap, pre);
    wrap.appendChild(pre);

    var btn = document.createElement('button');
    btn.type = 'button';
    btn.className = 'copy-code-btn';
    btn.textContent = '복사';
    btn.setAttribute('aria-label', '코드 복사');
    btn.addEventListener('click', function () {
      var codeText = pre.innerText || pre.textContent || '';
      if (!navigator.clipboard) return;
      navigator.clipboard.writeText(codeText).then(function () {
        btn.textContent = '복사됨';
        btn.classList.add('is-copied');
        setTimeout(function () {
          btn.textContent = '복사';
          btn.classList.remove('is-copied');
        }, 1600);
      }).catch(function () {});
    });
    wrap.appendChild(btn);
  });

  // Search modal
  var searchModal = document.getElementById('search-modal');
  var searchOpen = document.getElementById('search-open');
  var searchClose = document.getElementById('search-close');
  var searchBackdrop = document.getElementById('search-backdrop');
  var searchInput = document.getElementById('search-input');
  var searchResults = document.getElementById('search-results');
  var searchData = null;
  var selectedIdx = 0;

  function loadSearchIndex() {
    if (searchData !== null) return Promise.resolve(searchData);
    return fetch(baseURL + '/search-index.json')
      .then(function (res) { return res.json(); })
      .then(function (json) {
        searchData = Array.isArray(json) ? json : [];
        return searchData;
      })
      .catch(function () {
        searchData = [];
        return searchData;
      });
  }

  function renderResults(query) {
    if (!searchResults) return;
    var q = (query || '').trim().toLowerCase();
    var list = searchData || [];
    var matches;
    if (!q) {
      matches = list.filter(function (item) { return item.section === ''; }).slice(0, 10);
    } else {
      matches = list.filter(function (item) {
        return (
          item.title.toLowerCase().indexOf(q) !== -1 ||
          item.chapter.toLowerCase().indexOf(q) !== -1 ||
          item.section.toLowerCase().indexOf(q) !== -1 ||
          item.excerpt.toLowerCase().indexOf(q) !== -1
        );
      }).slice(0, 16);
    }

    selectedIdx = 0;
    searchResults.innerHTML = '';
    if (matches.length === 0) {
      var empty = document.createElement('div');
      empty.className = 'search-empty';
      empty.textContent = '일치하는 검색 결과가 없습니다.';
      searchResults.appendChild(empty);
      return;
    }

    matches.forEach(function (item, idx) {
      var a = document.createElement('a');
      a.className = 'search-result-item' + (idx === 0 ? ' is-selected' : '');
      a.href = item.url;

      var title = document.createElement('div');
      title.className = 'search-result-title';
      title.textContent = item.title;

      var excerpt = document.createElement('div');
      excerpt.className = 'search-result-excerpt';
      excerpt.textContent = item.excerpt;

      a.appendChild(title);
      a.appendChild(excerpt);
      a.addEventListener('click', function () {
        closeSearch();
      });
      searchResults.appendChild(a);
    });
  }

  function openSearch() {
    if (!searchModal) return;
    searchModal.hidden = false;
    if (searchInput) {
      searchInput.value = '';
      searchInput.focus();
    }
    loadSearchIndex().then(function () {
      renderResults(searchInput ? searchInput.value : '');
    });
  }

  function closeSearch() {
    if (!searchModal) return;
    searchModal.hidden = true;
  }

  if (searchOpen) searchOpen.addEventListener('click', openSearch);
  if (searchClose) searchClose.addEventListener('click', closeSearch);
  if (searchBackdrop) searchBackdrop.addEventListener('click', closeSearch);
  if (searchInput) {
    searchInput.addEventListener('input', function () {
      renderResults(searchInput.value);
    });
    searchInput.addEventListener('keydown', function (e) {
      var items = searchResults ? searchResults.querySelectorAll('.search-result-item') : [];
      if (items.length === 0) return;
      if (e.key === 'ArrowDown') {
        e.preventDefault();
        items[selectedIdx].classList.remove('is-selected');
        selectedIdx = (selectedIdx + 1) % items.length;
        items[selectedIdx].classList.add('is-selected');
        items[selectedIdx].scrollIntoView({ block: 'nearest' });
      } else if (e.key === 'ArrowUp') {
        e.preventDefault();
        items[selectedIdx].classList.remove('is-selected');
        selectedIdx = (selectedIdx - 1 + items.length) % items.length;
        items[selectedIdx].classList.add('is-selected');
        items[selectedIdx].scrollIntoView({ block: 'nearest' });
      } else if (e.key === 'Enter') {
        e.preventDefault();
        items[selectedIdx].click();
      }
    });
  }

  document.addEventListener('keydown', function (e) {
    if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
      e.preventDefault();
      if (searchModal && searchModal.hidden) {
        openSearch();
      } else {
        closeSearch();
      }
      return;
    }
    if (e.key === '/' && searchModal && searchModal.hidden) {
      var tag = document.activeElement ? document.activeElement.tagName : '';
      if (tag !== 'INPUT' && tag !== 'TEXTAREA' && !document.activeElement.isContentEditable) {
        e.preventDefault();
        openSearch();
      }
      return;
    }
    if (e.key === 'Escape') {
      if (searchModal && !searchModal.hidden) {
        closeSearch();
      } else if (sidebar && sidebar.classList.contains('is-open')) {
        setDrawerOpen(false);
      }
    }
  });
})();
