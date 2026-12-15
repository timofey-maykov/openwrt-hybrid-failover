'use strict';
'require baseclass';

// This template contains no router data. Resolve labels at query time so
// changing a display name does not change the identity of a traffic counter.
function dashboard() {
	var ds = { type:'prometheus', uid:'${datasource}' };
	var router = '{job="$job",instance="$instance"}';
	var section = '{job="$job",instance="$instance",section=~"$section"}';
	var prefix = 'hybrid_failover_channel_';
	function variable(name, label, query, multi) {
		return { type:'query', name:name, label:label, datasource:ds, query:query,
			refresh:1, multi:!!multi, includeAll:!!multi, sort:1, options:[],
			current:multi ? {text:'All',value:'$__all'} : {} };
	}
	function metric(key) { return prefix + key + section; }
	function named(expr) {
		return '(' + expr + ') * on(job,instance,section,channel) group_left(name,subscription) ' + metric('info');
	}
	var legend = '{{section}} / {{name}}';
	function target(id, expr, label) {
		return {refId:id, datasource:ds, expr:expr, legendFormat:label || '', editorMode:'code'};
	}
	function rate(key) { return 'rate(' + metric(key) + '[$__rate_interval])'; }
	function binary(off, on, offColor, onColor) {
		return [{type:'value',options:{'0':{text:off,color:offColor || 'red'},'1':{text:on,color:onColor || 'green'}}}];
	}
	var panels = [];
	function panel(title,type,x,y,w,h,targets,defaults,options) {
		panels.push({ id:panels.length+1, title:title, type:type, datasource:ds,
			gridPos:{x:x,y:y,w:w,h:h}, targets:targets,
			fieldConfig:{defaults:defaults || {}, overrides:[]}, options:options || {} });
	}
	function stat(title,x,w,expr,mappings,warn) {
		var defaults = { mappings:mappings || [], noValue:'—', decimals:0 };
		if (warn) defaults.thresholds = {mode:'absolute',steps:[{value:null,color:'green'},{value:1,color:'orange'}]};
		panel(title,'stat',x,0,w,4,[Object.assign(target('A',expr),{instant:true,range:false})],
			defaults,{colorMode:'value',graphMode:'none',textMode:'value'});
	}
	stat('Engine',0,4,'hybrid_failover_engine_running' + router,binary('Stopped','Running'));
	stat('Sample',4,4,'hybrid_failover_sample_fresh' + router,binary('Stale','Fresh','orange'));
	stat('Reachable',8,4,'sum(' + metric('up') + ')');
	stat('Excluded',12,4,'sum(' + metric('excluded') + ')',null,true);
	stat('Checks paused',16,4,'sum(' + metric('probes_paused') + ')',null,true);
	stat('Active connections',20,4,'sum(' + metric('active_connections') + ')');

	var labels = {section:'Section', name:'Server', subscription:'Subscription', channel:'ID'};
	var fields = [
		['up','Reachable'], ['probe_success','Last probe'], ['probe_duration_seconds','Latency (ms)'],
		['excluded','Excluded'], ['probes_paused','Paused'], ['active_connections','Active']
	];
	var table = fields.map(function(pair,i) {
		var ref = String.fromCharCode(65+i);
		labels['Value #' + ref] = pair[1];
		var expr = metric(pair[0]);
		if (pair[0] === 'probe_duration_seconds') expr += ' * 1000';
		return Object.assign(target(ref,named(expr)),{format:'table',instant:true,range:false});
	});
	panel('Channels','table',0,4,24,8,table,{custom:{minWidth:60},noValue:'—'},{showHeader:true});
	var grid = panels[panels.length-1];
	var caution = binary('No','Yes','green','orange');
	grid.fieldConfig.overrides = [
		['Section',88],['ID',96],['Reachable',104,binary('Down','Up')],['Last probe',106,binary('Fail','OK')],
		['Latency (ms)',118],['Excluded',96,caution],['Paused',84,caution],['Active',78]
	].map(function(col) {
		var props = [{id:'custom.width',value:col[1]}];
		if (col[2]) props.push({id:'mappings',value:col[2]},{id:'custom.cellOptions',value:{type:'color-text'}});
		return {matcher:{id:'byName',options:col[0]},properties:props};
	});
	grid.transformations = [
		{id:'merge',options:{}},
		{id:'organize',options:{excludeByName:{Time:true,__name__:true,instance:true,job:true},
			indexByName:{section:0,subscription:1,name:2,channel:3},renameByName:labels}}
	];
	panel('Probe latency','timeseries',0,12,12,8,[
		target('A',named(metric('probe_duration_seconds')+' * 1000'),legend)
	],{unit:'ms'});
	panel('Availability','state-timeline',12,12,12,8,[
		target('A',named(metric('up')),legend)
	],{mappings:binary('Down','Up')},{mergeValues:true,showValue:'never'});
	panel('Throughput','timeseries',0,20,12,8,[
		target('A',named(rate('receive_bytes_total')+' * 8'),'RX '+legend),
		target('B',named(rate('transmit_bytes_total')+' * -8'),'TX '+legend)
	],{unit:'bps'});
	panel('Active connections','timeseries',12,20,12,8,[
		target('A',named(metric('active_connections')),legend)
	],{decimals:0});
	panel('New connections','timeseries',0,28,12,8,[
		target('A',named(rate('connections_total')),legend)
	],{unit:'cps'});
	panel('Excluded from selection','state-timeline',12,28,12,8,[
		target('A',named(metric('excluded')),legend)
	],{mappings:binary('Eligible','Excluded','green','orange')},{mergeValues:true,showValue:'never'});
	return {
		title:'Hybrid Failover', tags:['openwrt','hybrid-failover'], timezone:'browser',
		schemaVersion:39, version:1, refresh:'15s', time:{from:'now-1h', to:'now'},
		templating:{list:[
			{type:'datasource',name:'datasource',label:'Prometheus',query:'prometheus',refresh:1,options:[]},
			variable('job','Job','label_values(hybrid_failover_engine_running, job)'),
			variable('instance','Router','label_values(hybrid_failover_engine_running{job="$job"}, instance)'),
			variable('section','Section','label_values(' + prefix + 'info' + router + ', section)',true)
		]}, panels:panels
	};
}

return baseclass.extend({ dashboard:dashboard });
