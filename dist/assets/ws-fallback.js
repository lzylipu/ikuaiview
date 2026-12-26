/*
 * iKuaiView — WebSocket 失败时自动回退到 /api/status 轮询。
 *
 * 背景：Dashboard 的实时数据只走 /ws。某些反向代理（Lucky/Nginx）没有转发
 * WebSocket 的 Upgrade（或改写了路径/头），浏览器握手失败后页面就只剩一堆
 * 空值。这里在原生 WebSocket 失败或断开时，透明地用同源 HTTP /api/status
 * 轮询出同样的 snapshot 消息，前端无需改动。
 */
(function () {
  'use strict';

  var NativeWS = window.WebSocket;
  if (!NativeWS || !window.fetch) return;

  var POLL_MS = 2000;
  var CONNECTING = NativeWS.CONNECTING;
  var OPEN = NativeWS.OPEN;
  var CLOSING = NativeWS.CLOSING;
  var CLOSED = NativeWS.CLOSED;

  function FallbackSocket(url, protocols) {
    var self = this;
    this.url = String(url);
    this.readyState = CONNECTING;
    this.binaryType = 'blob';
    this.bufferedAmount = 0;
    this.extensions = '';
    this.protocol = '';
    this.onopen = null;
    this.onclose = null;
    this.onerror = null;
    this.onmessage = null;
    this._listeners = {};
    this._closedByClient = false;
    this._opened = false;
    this._polling = false;
    this._pollTimer = null;
    this._native = null;

    if (!/(^|\/)ws(\?|$)/.test(this.url)) {
      this._native = protocols == null ? new NativeWS(url) : new NativeWS(url, protocols);
      return;
    }

    try {
      this._native = protocols == null ? new NativeWS(url) : new NativeWS(url, protocols);
    } catch (err) {
      this._startPolling();
      return;
    }

    var native = this._native;
    native.onopen = function (ev) {
      if (self._closedByClient) return;
      self._setOpen();
      self._emitEvent('open', ev);
    };
    native.onmessage = function (ev) {
      if (self._closedByClient) return;
      self._emitEvent('message', ev);
    };
    native.onerror = function () {
      if (!self._closedByClient && !self._opened) self._startPolling();
    };
    native.onclose = function () {
      if (self._closedByClient) return;
      if (self._native === native) self._native = null;
      self._startPolling();
    };
  }

  FallbackSocket.prototype._setOpen = function () {
    if (this._closedByClient || this.readyState === OPEN) return;
    this._opened = true;
    this.readyState = OPEN;
    this._emitEvent('open', { type: 'open', target: this });
  };

  FallbackSocket.prototype._emitEvent = function (type, ev) {
    var handler = this['on' + type];
    if (typeof handler === 'function') {
      try { handler.call(this, ev); } catch (err) { setTimeout(function () { throw err; }, 0); }
    }
    var list = this._listeners[type];
    if (list && list.length) {
      for (var i = 0; i < list.length; i++) {
        try { list[i].call(this, ev); } catch (err) { setTimeout(function () { throw err; }, 0); }
      }
    }
  };

  FallbackSocket.prototype._emitMessage = function (payload) {
    this._emitEvent('message', { type: 'message', data: JSON.stringify(payload), target: this });
  };

  FallbackSocket.prototype._startPolling = function () {
    if (this._closedByClient || this._polling) return;
    this._polling = true;
    if (this._native) {
      var native = this._native;
      this._native = null;
      native.onopen = native.onmessage = native.onerror = native.onclose = null;
      try { native.close(); } catch (err) { /* ignore */ }
    }
    this._poll();
  };

  FallbackSocket.prototype._poll = function () {
    var self = this;
    if (this._closedByClient) return;
    window.fetch('/api/status', { cache: 'no-store', credentials: 'same-origin' })
      .then(function (response) {
        if (!response.ok) throw new Error('HTTP ' + response.status);
        return response.json();
      })
      .then(function (data) {
        if (self._closedByClient) return;
        self._setOpen();
        self._emitMessage({ type: 'snapshot', data: data });
        self._emitMessage({
          type: 'connection_status',
          connected: true,
          lastPoll: typeof data.timestamp === 'string' ? data.timestamp : null
        });
      })
      .catch(function () { /* 下一次继续重试；保留上一份数据 */ })
      .then(function () {
        if (self._closedByClient) return;
        self._pollTimer = window.setTimeout(function () { self._poll(); }, POLL_MS);
      });
  };

  FallbackSocket.prototype.send = function (data) {
    if (this._native && this._native.readyState === OPEN) {
      this._native.send(data);
    }
  };

  FallbackSocket.prototype.close = function (code, reason) {
    if (this._closedByClient) return;
    this._closedByClient = true;
    if (this._pollTimer) {
      window.clearTimeout(this._pollTimer);
      this._pollTimer = null;
    }
    if (this._native) {
      var native = this._native;
      this._native = null;
      native.onopen = native.onmessage = native.onerror = native.onclose = null;
      try { native.close(code, reason); } catch (err) { /* ignore */ }
    }
    var wasOpen = this.readyState === OPEN;
    this.readyState = CLOSED;
    if (wasOpen) {
      var self = this;
      window.setTimeout(function () {
        self._emitEvent('close', { type: 'close', code: code || 1000, reason: reason || '', wasClean: true, target: self });
      }, 0);
    }
  };

  FallbackSocket.prototype.addEventListener = function (type, listener) {
    if (typeof listener !== 'function') return;
    var list = this._listeners[type] || (this._listeners[type] = []);
    if (list.indexOf(listener) < 0) list.push(listener);
  };

  FallbackSocket.prototype.removeEventListener = function (type, listener) {
    var list = this._listeners[type];
    if (!list) return;
    var index = list.indexOf(listener);
    if (index >= 0) list.splice(index, 1);
  };

  FallbackSocket.CONNECTING = CONNECTING;
  FallbackSocket.OPEN = OPEN;
  FallbackSocket.CLOSING = CLOSING;
  FallbackSocket.CLOSED = CLOSED;
  FallbackSocket.prototype.CONNECTING = CONNECTING;
  FallbackSocket.prototype.OPEN = OPEN;
  FallbackSocket.prototype.CLOSING = CLOSING;
  FallbackSocket.prototype.CLOSED = CLOSED;

  window.WebSocket = FallbackSocket;
})();
