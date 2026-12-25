export namespace main {
	
	export class AppItem {
	    name: string;
	    path: string;
	
	    static createFrom(source: any = {}) {
	        return new AppItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.path = source["path"];
	    }
	}
	export class AppMeta {
	    debugMode: boolean;
	    exeDir: string;
	    coreBinaryPath: string;
	    traceEnabled: boolean;
	    traceMaxPackets: number;
	    activeTraceFile: string;
	    activeMode: string;
	
	    static createFrom(source: any = {}) {
	        return new AppMeta(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.debugMode = source["debugMode"];
	        this.exeDir = source["exeDir"];
	        this.coreBinaryPath = source["coreBinaryPath"];
	        this.traceEnabled = source["traceEnabled"];
	        this.traceMaxPackets = source["traceMaxPackets"];
	        this.activeTraceFile = source["activeTraceFile"];
	        this.activeMode = source["activeMode"];
	    }
	}
	export class CoreLogEntry {
	    time: string;
	    stream: string;
	    line: string;
	
	    static createFrom(source: any = {}) {
	        return new CoreLogEntry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.time = source["time"];
	        this.stream = source["stream"];
	        this.line = source["line"];
	    }
	}
	export class TraceFileSummary {
	    name: string;
	    path: string;
	    sizeBytes: number;
	    modTime: string;
	    active: boolean;
	
	    static createFrom(source: any = {}) {
	        return new TraceFileSummary(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.path = source["path"];
	        this.sizeBytes = source["sizeBytes"];
	        this.modTime = source["modTime"];
	        this.active = source["active"];
	    }
	}
	export class LivePacketMeta {
	    index: number;
	    timeMs: number;
	    dir: string;
	    src: string;
	    dst: string;
	    proto: string;
	    summary: string;
	    size: number;
	    entropy: number;
	
	    static createFrom(source: any = {}) {
	        return new LivePacketMeta(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.index = source["index"];
	        this.timeMs = source["timeMs"];
	        this.dir = source["dir"];
	        this.src = source["src"];
	        this.dst = source["dst"];
	        this.proto = source["proto"];
	        this.summary = source["summary"];
	        this.size = source["size"];
	        this.entropy = source["entropy"];
	    }
	}
	export class LiveTraceState {
	    available: boolean;
	    traceFile: string;
	    fileSizeBytes: number;
	    durationMs: number;
	    capturedPackets: number;
	    totalPacketsEver: number;
	    maxPackets: number;
	    totalBytes: number;
	    opusCount: number;
	    vp8Count: number;
	    distinctVp8Frames: number;
	    stunCount: number;
	    dtlsCount: number;
	    srtcpCount: number;
	    meanMediaEntropy: number;
	    aggregateEntropy: number;
	    controlEntropy: number;
	    weightedEntropy: number;
	    sawStunBinding: boolean;
	    sawClientHello: boolean;
	    sawHelloVerify: boolean;
	    sawCertRequest: boolean;
	    sawSrtpActive: boolean;
	    recentPackets: LivePacketMeta[];
	    updatedAtUnixMs: number;
	
	    static createFrom(source: any = {}) {
	        return new LiveTraceState(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.available = source["available"];
	        this.traceFile = source["traceFile"];
	        this.fileSizeBytes = source["fileSizeBytes"];
	        this.durationMs = source["durationMs"];
	        this.capturedPackets = source["capturedPackets"];
	        this.totalPacketsEver = source["totalPacketsEver"];
	        this.maxPackets = source["maxPackets"];
	        this.totalBytes = source["totalBytes"];
	        this.opusCount = source["opusCount"];
	        this.vp8Count = source["vp8Count"];
	        this.distinctVp8Frames = source["distinctVp8Frames"];
	        this.stunCount = source["stunCount"];
	        this.dtlsCount = source["dtlsCount"];
	        this.srtcpCount = source["srtcpCount"];
	        this.meanMediaEntropy = source["meanMediaEntropy"];
	        this.aggregateEntropy = source["aggregateEntropy"];
	        this.controlEntropy = source["controlEntropy"];
	        this.weightedEntropy = source["weightedEntropy"];
	        this.sawStunBinding = source["sawStunBinding"];
	        this.sawClientHello = source["sawClientHello"];
	        this.sawHelloVerify = source["sawHelloVerify"];
	        this.sawCertRequest = source["sawCertRequest"];
	        this.sawSrtpActive = source["sawSrtpActive"];
	        this.recentPackets = this.convertValues(source["recentPackets"], LivePacketMeta);
	        this.updatedAtUnixMs = source["updatedAtUnixMs"];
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
	export class DebugStatePayload {
	    meta: AppMeta;
	    trace: LiveTraceState;
	    coreLogs: CoreLogEntry[];
	    savedTraces: TraceFileSummary[];
	
	    static createFrom(source: any = {}) {
	        return new DebugStatePayload(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.meta = this.convertValues(source["meta"], AppMeta);
	        this.trace = this.convertValues(source["trace"], LiveTraceState);
	        this.coreLogs = this.convertValues(source["coreLogs"], CoreLogEntry);
	        this.savedTraces = this.convertValues(source["savedTraces"], TraceFileSummary);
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
	
	
	export class Profile {
	    id: string;
	    name: string;
	    uri: string;
	    server: string;
	    auth: string;
	    sni: string;
	    insecure: boolean;
	    pinSHA256: string;
	    ech?: string;
	    obfs: string;
	    flag: string;
	    selected: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Profile(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.uri = source["uri"];
	        this.server = source["server"];
	        this.auth = source["auth"];
	        this.sni = source["sni"];
	        this.insecure = source["insecure"];
	        this.pinSHA256 = source["pinSHA256"];
	        this.ech = source["ech"];
	        this.obfs = source["obfs"];
	        this.flag = source["flag"];
	        this.selected = source["selected"];
	    }
	}
	export class RoutingRule {
	    id: string;
	    type: string;
	    value: string;
	    action: string;
	    enabled: boolean;
	    comment?: string;
	
	    static createFrom(source: any = {}) {
	        return new RoutingRule(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.type = source["type"];
	        this.value = source["value"];
	        this.action = source["action"];
	        this.enabled = source["enabled"];
	        this.comment = source["comment"];
	    }
	}
	export class RoutingConfig {
	    version: number;
	    mode: string;
	    ruleOrder: string;
	    presets: string[];
	    rules: RoutingRule[];
	    perAppMode: string;
	    selectedApps: AppItem[];
	
	    static createFrom(source: any = {}) {
	        return new RoutingConfig(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.version = source["version"];
	        this.mode = source["mode"];
	        this.ruleOrder = source["ruleOrder"];
	        this.presets = source["presets"];
	        this.rules = this.convertValues(source["rules"], RoutingRule);
	        this.perAppMode = source["perAppMode"];
	        this.selectedApps = this.convertValues(source["selectedApps"], AppItem);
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
	export class RoutingPresetInfo {
	    id: string;
	    name: string;
	    description: string;
	    domainCount: number;
	    cidrCount: number;
	
	    static createFrom(source: any = {}) {
	        return new RoutingPresetInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.description = source["description"];
	        this.domainCount = source["domainCount"];
	        this.cidrCount = source["cidrCount"];
	    }
	}
	
	export class Status {
	    connected: boolean;
	    connecting: boolean;
	    coreConnected: boolean;
	    mode: string;
	    downSpeed: string;
	    upSpeed: string;
	    downBps: number;
	    upBps: number;
	    ping: number;
	    runtime: string;
	    lastError?: string;
	
	    static createFrom(source: any = {}) {
	        return new Status(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.connected = source["connected"];
	        this.connecting = source["connecting"];
	        this.coreConnected = source["coreConnected"];
	        this.mode = source["mode"];
	        this.downSpeed = source["downSpeed"];
	        this.upSpeed = source["upSpeed"];
	        this.downBps = source["downBps"];
	        this.upBps = source["upBps"];
	        this.ping = source["ping"];
	        this.runtime = source["runtime"];
	        this.lastError = source["lastError"];
	    }
	}

}

