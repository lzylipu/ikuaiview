/* iKuaiView 显示修正脚本 —— 后端单独提供，不改动 dist 里任何前端产物。
 * 这里只保留两件事：
 *   1) 窄屏断点切换后自动刷新一次（原版前端丢格问题）
 *   2) 系统状态卡片左上角的图标换成路由器外形
 * 运行时长、版本号的显示完全交回原版前端（与 GitHub 最后一版一致）。 */
(function () {
  var MOBILE_MAX = 820;

  if (window.matchMedia) {
    window
      .matchMedia('(max-width: ' + MOBILE_MAX + 'px)')
      .addEventListener('change', repairMobileLayout);
  }

  /* 窄屏断点切换时，前端自己重排会把 WAN 卡片里的「已记录用量」那一格丢掉
   * （DOM 里直接消失，等数据刷新也不会回来），刷新一次才正常。
   * 这里检测到这种缺格就自动刷新一次，相当于替用户手动刷新。 */
  function repairMobileLayout() {
    if (window.innerWidth > MOBILE_MAX) return;
    window.setTimeout(function () {
      var card = document.querySelector('.router-wan-card');
      if (!card || !card.querySelector('.rate-box.identity-ip')) return;
      if (card.querySelector('.rate-box.usage')) return;
      var key = 'iv-layout-repair';
      var last = Number(window.sessionStorage.getItem(key) || 0);
      if (Date.now() - last < 3000) return;
      try {
        window.sessionStorage.setItem(key, String(Date.now()));
      } catch (e) {
        return;
      }
      window.location.reload();
    }, 400);
  }

  /* 系统状态卡片左上角原本是 feather 的「硬盘」图标，换成路由器外形
   * （机身 + 两根天线 + 指示灯），线条粗细、尺寸跟原图标保持一致。 */
  var ROUTER_SVG =
    '<svg xmlns="http://www.w3.org/2000/svg" width="28" height="28" viewBox="0 0 24 24"' +
    ' fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round"' +
    ' stroke-linejoin="round" class="feather feather-router" data-iv-router="1">' +
    '<rect x="2.5" y="13" width="19" height="7.5" rx="2"></rect>' +
    '<path d="M6 16.8h.01"></path><path d="M9 16.8h.01"></path><path d="M12 16.8h.01"></path>' +
    '<path d="M18.4 13l1.1-4.1"></path><circle cx="19.7" cy="7.8" r="1.2"></circle>' +
    '<path d="M5.6 13l-1.1-4.1"></path><circle cx="4.3" cy="7.8" r="1.2"></circle>' +
    '</svg>';

  function patchDeviceIcon() {
    var icons = document.querySelectorAll('.system-status-card .device-icon svg');
    for (var i = 0; i < icons.length; i++) {
      var svg = icons[i];
      if (svg.getAttribute('data-iv-router')) continue;
      if (!svg.parentNode) continue;
      var holder = document.createElement('span');
      holder.innerHTML = ROUTER_SVG;
      var next = holder.firstChild;
      if (!next) continue;
      svg.parentNode.replaceChild(next, svg);
    }
  }

  patchDeviceIcon();
  window.setInterval(patchDeviceIcon, 1500);

  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', patchDeviceIcon);
  } else {
    patchDeviceIcon();
  }
})();
