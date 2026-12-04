/*
 * iKuaiView — 右上角「配置」入口
 *
 * 这是一个独立的小脚本，只在页面上补一个齿轮按钮（跳转 /wizard 配置页），
 * 不改动 Vue 打包产物里的任何组件、样式或逻辑。
 * 之所以单独注入而不重编译前端：前端产物保持与 GitHub 9 月最后一版逐字节一致。
 */
(function () {
  'use strict';

  var CONFIG_PATH = '/admin';
  var SCOPE_ATTR = 'data-v-e695946d'; // TopNavbar 的 scoped CSS 作用域标识
  var GEAR_SVG =
    '<svg xmlns="http://www.w3.org/2000/svg" width="18" height="18" viewBox="0 0 24 24" ' +
    'fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" ' +
    'stroke-linejoin="round">' +
    '<circle cx="12" cy="12" r="3"></circle>' +
    '<path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 0 1 0 2.83 2 2 0 0 1-2.83 0l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 0 1-2 2 2 2 0 0 1-2-2v-.09A1.65 1.65 0 0 0 9 19.4a1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 0 1-2.83 0 2 2 0 0 1 0-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 0 1-2-2 2 2 0 0 1 2-2h.09A1.65 1.65 0 0 0 4.6 9a1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 0 1 0-2.83 2 2 0 0 1 2.83 0l.06.06a1.65 1.65 0 0 0 1.82.33H9a1.65 1.65 0 0 0 1-1.51V3a2 2 0 0 1 2-2 2 2 0 0 1 2 2v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 0 1 2.83 0 2 2 0 0 1 0 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82V9a1.65 1.65 0 0 0 1.51 1H21a2 2 0 0 1 2 2 2 2 0 0 1-2 2h-.09a1.65 1.65 0 0 0-1.51 1z"></path>' +
    '</svg>';

  function go() {
    // /admin 是后端提供的独立配置页，不在 SPA 路由表内，必须整页跳转。
    window.location.assign(CONFIG_PATH);
  }

  function mount() {
    var right = document.querySelector('.navbar-right');
    if (!right) return;
    if (right.querySelector('[data-iv-config-entry]')) return;

    var link = document.createElement('a');
    link.className = 'icon-button';
    link.href = CONFIG_PATH;
    link.title = '配置';
    link.setAttribute('aria-label', '配置');
    link.setAttribute('data-iv-config-entry', '1');
    link.setAttribute(SCOPE_ATTR, '');
    link.style.display = 'grid';
    link.innerHTML = '<span class="feather-icon" style="display:inline-flex;width:18px;height:18px;flex-shrink:0">' + GEAR_SVG + '</span>';
    link.addEventListener('click', function (event) {
      event.preventDefault();
      go();
    });

    // 主题按钮在最右，配置入口排在它右边（即整条导航栏最右）
    right.appendChild(link);
  }

  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', mount);
  } else {
    mount();
  }
  var observer = new MutationObserver(mount);
  observer.observe(document.documentElement, { childList: true, subtree: true });
})();
