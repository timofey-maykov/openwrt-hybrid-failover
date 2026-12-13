const fs = require('node:fs');
const vm = require('node:vm');
const assert = require('node:assert/strict');
const source = fs.readFileSync('luci/root/www/luci-static/resources/view/hybrid-failover/routing.js', 'utf8');
const context = {
 L: { toArray: v => Array.isArray(v) ? v : v == null ? [] : [v] },
 _: s => s, Event,
 dom: { bindClassInstance() {} },
 ui: { AbstractElement: { extend(methods) {
  function Widget(...args) { methods.__init__.apply(this, args); }
  Widget.prototype = { setUpdateEvents() {}, setChangeEvents() {}, ...methods };
  return Widget;
 } } },
 E(tag, attrs, children) {
  const node = new EventTarget();
  node.attrs = { ...attrs }; node.children = children;
  node.setAttribute = (k, v) => { node.attrs[k] = v; };
  node.classList = { toggle(k, on) { node.attrs[k] = on; } };
  return node;
 }
};
vm.createContext(context);
vm.runInContext("String.prototype.format = function(n) { return this.replace('%d', n); };", context);
vm.runInContext(source.slice(source.indexOf('var ChipsWidget ='), source.indexOf('var CBIChips =')), context);
const stored = ['youtube'];
const widget = new context.ChipsWidget(stored, { youtube: 'YouTube', telegram: 'Telegram' }, {});
widget.render();
assert.equal(widget.countEl.textContent, 'Выбрано: 1');
const click = key => widget.chips[key].attrs.click({ preventDefault() {} });
click('telegram');
assert.deepEqual(stored, ['youtube'], 'click must not mutate LuCI cfgvalue or saving skips the write');
assert.deepEqual(Array.from(widget.getValue()), ['youtube', 'telegram']);
const saved = widget.getValue();
const reopened = new context.ChipsWidget(saved, { youtube: 'YouTube', telegram: 'Telegram' }, {});
reopened.render();
assert.equal(reopened.chips.telegram.attrs['aria-pressed'], 'true');
click('youtube'); click('telegram');
assert.equal(widget.getValue().length, 0, 'removing all lists must save an empty selection');
const reset = ['telegram'];
widget.setValue(reset);
assert.equal(widget.chips.youtube.attrs['aria-pressed'], 'false');
assert.equal(widget.chips.telegram.attrs['aria-pressed'], 'true');
click('telegram');
assert.deepEqual(reset, ['telegram'], 'setValue must also detach the saved array');
console.log('routing widgets: selection, clearing, reopening and setValue passed');

// The first two links use the same account, so ListRoutes omits the second.
context.parseLink = () => ({ scheme: 'vless', host: '192.0.2.1', port: '443' });
vm.runInContext(source.slice(source.indexOf('function defaultChannelName('), source.indexOf('var ChipsWidget =')), context);
const routes = context.channelRoutes({ name: 'glob', channels: [
 { primary: true, name: 'VPN' },
 { index: 1, tag: 'glob-1-out', name: 'First' },
 { index: 3, name: 'Third' }
] });
const links = ['one', 'two', 'three'];
const live = [1, 2, 3].map(n => ({ name: 'glob-' + n + '-out', delay_ms: n * 10, display: '192.0.2.1:443' }));
const list = new context.ChannelListWidget(links, { section: 'glob', routes, live });
assert.equal(list.nameByLink.one, 'First');
assert.equal(list.nameByLink.two, undefined);
assert.equal(list.nameByLink.three, 'Third');
assert.equal(list.liveByLink.two.delay_ms, 20);
assert.equal(list.liveByLink.three.delay_ms, 30);
const stale = new context.ChannelListWidget(links, { section: 'glob', routes, live: [live[0], live[2]] });
assert.equal(stale.liveByLink.two, undefined, 'missing probe must not use a neighbour on the same host');
assert.equal(context.channelRoutes({ channels: [{ tag: 'glob-3-out', name: 'Third' }] })[2].name, 'Third');
console.log('routing widgets: per-link names and delays preserved');
