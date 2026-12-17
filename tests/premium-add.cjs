// Exercise the real LuCI dialog with an in-memory DOM and RPC transport.
const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');
let root, reloaded = false;
const requests = [];
function E(tag, attrs = {}, children = []) {
	return {
		tag, attrs, children:[].concat(children), value:'', isConnected:true,
		get options() { return this.children; },
		getAttribute(k) { return attrs[k]; },
		setAttribute(k,v) { attrs[k] = v; },
		addEventListener() {},
		appendChild(c) { this.children.push(c); },
		replaceChildren(...c) { this.children = c; }
	};
}
const ctx = vm.createContext({
	E, _:x=>x, baseclass:{extend:x=>x}, uci:{changes:async()=>({})},
	hfui:{unwrapData:x=>x}, window:{location:{reload(){ reloaded=true; }}},
	ui:{showModal(title,nodes){ root=nodes[0]; }, hideModal(){}},
	rpc:{declare:()=>async raw=>{
		const req = JSON.parse(raw);
		requests.push(req);
		if (req.action === 'premium') return {ok:true, revision:'current', amnezia:{
			max_device_count:7, active_device_count:5, protocol:'vless',
			available_countries:[{server_country_code:'nl', available_protocols:['vless']}]
		}};
		return {ok:true,resized:true};
	}}
});
const src = fs.readFileSync('luci/root/www/luci-static/resources/hybrid-failover/hf-setup.js','utf8');
vm.runInContext('String.prototype.format = function(){return String(this)}; (function(){'+src+'})().addPremium()',ctx);
function all(n) { return [n,...(n.children || []).flatMap(all)]; }
function click(title) {
	all(root).find(n=>n.tag==='button' && n.children[0]===title).attrs.click();
	return new Promise(resolve=>setImmediate(resolve));
}
(async()=>{
	const field=all(root).find(n=>n.tag==='input');
	assert.equal(field.attrs.type,'password');
	field.value='vpn://example';
	await click('Проверить');
	const count=all(root).find(n=>n.attrs?.['aria-label']==='Количество подключений');
	assert.equal(count.options.length,7);
	assert.equal(count.options[1].disabled,false);
	assert.equal(count.options[2].disabled,true);
	await click('Добавить');
	assert.deepEqual(requests.map(r=>r.action),['premium','append']);
	assert.equal(requests[1].revision,'current');
	assert.equal(requests[1].amneziaProtocol,'vless');
	assert.equal(requests[1].amneziaCount,1);
	assert.equal(requests[1].amneziaCountry,'');
	assert.equal(field.value,'');
	assert(reloaded);
	console.log('Premium dialog passed');
})();
