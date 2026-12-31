export namespace main {
	
	export class TypeCount {
	    type: string;
	    count: number;
	
	    static createFrom(source: any = {}) {
	        return new TypeCount(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.type = source["type"];
	        this.count = source["count"];
	    }
	}
	export class Bucket {
	    label: string;
	    count: number;
	    bytes: number;
	
	    static createFrom(source: any = {}) {
	        return new Bucket(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.label = source["label"];
	        this.count = source["count"];
	        this.bytes = source["bytes"];
	    }
	}
	export class KeyMeta {
	    key: string;
	    type: string;
	    ttl: number;
	    size: number;
	    encoding: string;
	    len: number;
	
	    static createFrom(source: any = {}) {
	        return new KeyMeta(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	        this.type = source["type"];
	        this.ttl = source["ttl"];
	        this.size = source["size"];
	        this.encoding = source["encoding"];
	        this.len = source["len"];
	    }
	}
	export class PrefixStat {
	    prefix: string;
	    keys: number;
	    bytes: number;
	    avgSize: number;
	
	    static createFrom(source: any = {}) {
	        return new PrefixStat(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.prefix = source["prefix"];
	        this.keys = source["keys"];
	        this.bytes = source["bytes"];
	        this.avgSize = source["avgSize"];
	    }
	}
	export class Analysis {
	    sampled: number;
	    scanned: number;
	    prefixes: PrefixStat[];
	    topKeys: KeyMeta[];
	    ttlBuckets: Bucket[];
	    typeBuckets: TypeCount[];
	    totalBytes: number;
	    noTTL: number;
	    nodes: number;
	    visibleKeys: number;
	    exhausted: boolean;
	    reportedMasters: number;
	
	    static createFrom(source: any = {}) {
	        return new Analysis(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sampled = source["sampled"];
	        this.scanned = source["scanned"];
	        this.prefixes = this.convertValues(source["prefixes"], PrefixStat);
	        this.topKeys = this.convertValues(source["topKeys"], KeyMeta);
	        this.ttlBuckets = this.convertValues(source["ttlBuckets"], Bucket);
	        this.typeBuckets = this.convertValues(source["typeBuckets"], TypeCount);
	        this.totalBytes = source["totalBytes"];
	        this.noTTL = source["noTTL"];
	        this.nodes = source["nodes"];
	        this.visibleKeys = source["visibleKeys"];
	        this.exhausted = source["exhausted"];
	        this.reportedMasters = source["reportedMasters"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class CmdResult {
	    kind: string;
	    value: any;
	    raw: string;
	    elapsedMs: number;
	    wrote: boolean;
	
	    static createFrom(source: any = {}) {
	        return new CmdResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.value = source["value"];
	        this.raw = source["raw"];
	        this.elapsedMs = source["elapsedMs"];
	        this.wrote = source["wrote"];
	    }
	}
	export class ConnConfig {
	    id: string;
	    name: string;
	    addr: string;
	    password: string;
	    db: number;
	    readonly: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ConnConfig(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.addr = source["addr"];
	        this.password = source["password"];
	        this.db = source["db"];
	        this.readonly = source["readonly"];
	    }
	}
	export class DBStat {
	    index: number;
	    keys: number;
	    expires: number;
	
	    static createFrom(source: any = {}) {
	        return new DBStat(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.index = source["index"];
	        this.keys = source["keys"];
	        this.expires = source["expires"];
	    }
	}
	export class KV {
	    field: string;
	    value: string;
	    score: number;
	
	    static createFrom(source: any = {}) {
	        return new KV(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.field = source["field"];
	        this.value = source["value"];
	        this.score = source["score"];
	    }
	}
	export class KeyDetail {
	    key: string;
	    type: string;
	    ttl: number;
	    size: number;
	    encoding: string;
	    len: number;
	    value: string;
	    rawB64?: string;
	    fields: KV[];
	    cursor: number;
	    cursorStr: string;
	    hasMore: boolean;
	    truncated: boolean;
	
	    static createFrom(source: any = {}) {
	        return new KeyDetail(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	        this.type = source["type"];
	        this.ttl = source["ttl"];
	        this.size = source["size"];
	        this.encoding = source["encoding"];
	        this.len = source["len"];
	        this.value = source["value"];
	        this.rawB64 = source["rawB64"];
	        this.fields = this.convertValues(source["fields"], KV);
	        this.cursor = source["cursor"];
	        this.cursorStr = source["cursorStr"];
	        this.hasMore = source["hasMore"];
	        this.truncated = source["truncated"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class KeyPage {
	    cursor: string;
	    keys: KeyMeta[];
	    done: boolean;
	
	    static createFrom(source: any = {}) {
	        return new KeyPage(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.cursor = source["cursor"];
	        this.keys = this.convertValues(source["keys"], KeyMeta);
	        this.done = source["done"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class KeySearch {
	    keys: KeyMeta[];
	    exhausted: boolean;
	    truncated: boolean;
	    elapsedMs: number;
	
	    static createFrom(source: any = {}) {
	        return new KeySearch(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.keys = this.convertValues(source["keys"], KeyMeta);
	        this.exhausted = source["exhausted"];
	        this.truncated = source["truncated"];
	        this.elapsedMs = source["elapsedMs"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class MemPart {
	    name: string;
	    bytes: number;
	
	    static createFrom(source: any = {}) {
	        return new MemPart(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.bytes = source["bytes"];
	    }
	}
	export class OpRecord {
	    id: string;
	    seq: number;
	    time: number;
	    addr: string;
	    db: number;
	    kind: string;
	    title: string;
	    key: string;
	    keys?: string[];
	    field?: string;
	    before: string;
	    after: string;
	    existed: boolean;
	    ttl: number;
	    ttls?: Record<string, number>;
	    dumps?: Record<string, string>;
	    types?: Record<string, string>;
	    undoable: boolean;
	    undoHint: string;
	    note: string;
	    command: string;
	    reverted: boolean;
	    revertedAt: number;
	    revertOf: string;
	    revertInfo: string;
	
	    static createFrom(source: any = {}) {
	        return new OpRecord(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.seq = source["seq"];
	        this.time = source["time"];
	        this.addr = source["addr"];
	        this.db = source["db"];
	        this.kind = source["kind"];
	        this.title = source["title"];
	        this.key = source["key"];
	        this.keys = source["keys"];
	        this.field = source["field"];
	        this.before = source["before"];
	        this.after = source["after"];
	        this.existed = source["existed"];
	        this.ttl = source["ttl"];
	        this.ttls = source["ttls"];
	        this.dumps = source["dumps"];
	        this.types = source["types"];
	        this.undoable = source["undoable"];
	        this.undoHint = source["undoHint"];
	        this.note = source["note"];
	        this.command = source["command"];
	        this.reverted = source["reverted"];
	        this.revertedAt = source["revertedAt"];
	        this.revertOf = source["revertOf"];
	        this.revertInfo = source["revertInfo"];
	    }
	}
	export class Overview {
	    version: string;
	    role: string;
	    mode: string;
	    uptimeSeconds: number;
	    clients: number;
	    usedMemory: number;
	    peakMemory: number;
	    maxMemory: number;
	    fragRatio: number;
	    totalKeys: number;
	    keyspaceHits: number;
	    keyspaceMisses: number;
	    hitRate: number;
	    opsPerSec: number;
	    totalCommands: number;
	    evicted: number;
	    expiredKeys: number;
	    connectedAt: string;
	    dbs: DBStat[];
	    memBreakdown: MemPart[];
	    types: TypeCount[];
	    slowLogLen: number;
	    timestamp: number;
	
	    static createFrom(source: any = {}) {
	        return new Overview(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.version = source["version"];
	        this.role = source["role"];
	        this.mode = source["mode"];
	        this.uptimeSeconds = source["uptimeSeconds"];
	        this.clients = source["clients"];
	        this.usedMemory = source["usedMemory"];
	        this.peakMemory = source["peakMemory"];
	        this.maxMemory = source["maxMemory"];
	        this.fragRatio = source["fragRatio"];
	        this.totalKeys = source["totalKeys"];
	        this.keyspaceHits = source["keyspaceHits"];
	        this.keyspaceMisses = source["keyspaceMisses"];
	        this.hitRate = source["hitRate"];
	        this.opsPerSec = source["opsPerSec"];
	        this.totalCommands = source["totalCommands"];
	        this.evicted = source["evicted"];
	        this.expiredKeys = source["expiredKeys"];
	        this.connectedAt = source["connectedAt"];
	        this.dbs = this.convertValues(source["dbs"], DBStat);
	        this.memBreakdown = this.convertValues(source["memBreakdown"], MemPart);
	        this.types = this.convertValues(source["types"], TypeCount);
	        this.slowLogLen = source["slowLogLen"];
	        this.timestamp = source["timestamp"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class ReqEntry {
	    id: string;
	    seq: number;
	    time: number;
	    addr: string;
	    db: number;
	    command: string;
	    kind: string;
	    output: string;
	    elapsedMs: number;
	    wrote: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ReqEntry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.seq = source["seq"];
	        this.time = source["time"];
	        this.addr = source["addr"];
	        this.db = source["db"];
	        this.command = source["command"];
	        this.kind = source["kind"];
	        this.output = source["output"];
	        this.elapsedMs = source["elapsedMs"];
	        this.wrote = source["wrote"];
	    }
	}
	export class SlowEntry {
	    id: number;
	    time: number;
	    durationUs: number;
	    args: string[];
	    command: string;
	    clientAddr: string;
	
	    static createFrom(source: any = {}) {
	        return new SlowEntry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.time = source["time"];
	        this.durationUs = source["durationUs"];
	        this.args = source["args"];
	        this.command = source["command"];
	        this.clientAddr = source["clientAddr"];
	    }
	}
	export class TopoNode {
	    id: string;
	    address: string;
	    role: string;
	    masterId: string;
	    flags: string;
	    slots: string;
	    online: boolean;
	
	    static createFrom(source: any = {}) {
	        return new TopoNode(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.address = source["address"];
	        this.role = source["role"];
	        this.masterId = source["masterId"];
	        this.flags = source["flags"];
	        this.slots = source["slots"];
	        this.online = source["online"];
	    }
	}
	export class Topology {
	    mode: string;
	    nodes: TopoNode[];
	
	    static createFrom(source: any = {}) {
	        return new Topology(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.mode = source["mode"];
	        this.nodes = this.convertValues(source["nodes"], TopoNode);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class UpdateDownloadResult {
	    path: string;
	    bytes: number;
	    verified: string;
	
	    static createFrom(source: any = {}) {
	        return new UpdateDownloadResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.bytes = source["bytes"];
	        this.verified = source["verified"];
	    }
	}
	export class UpdateInfo {
	    current: string;
	    latest: string;
	    hasUpdate: boolean;
	    notes: string;
	    published: string;
	    assetName: string;
	    assetUrl: string;
	    assetSize: number;
	    digest: string;
	    pageUrl: string;
	    canSelfUpdate: boolean;
	    skipReason: string;
	
	    static createFrom(source: any = {}) {
	        return new UpdateInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.current = source["current"];
	        this.latest = source["latest"];
	        this.hasUpdate = source["hasUpdate"];
	        this.notes = source["notes"];
	        this.published = source["published"];
	        this.assetName = source["assetName"];
	        this.assetUrl = source["assetUrl"];
	        this.assetSize = source["assetSize"];
	        this.digest = source["digest"];
	        this.pageUrl = source["pageUrl"];
	        this.canSelfUpdate = source["canSelfUpdate"];
	        this.skipReason = source["skipReason"];
	    }
	}

}

