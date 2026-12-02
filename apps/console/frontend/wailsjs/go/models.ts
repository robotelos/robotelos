export namespace main {
	
	export class DeploymentDTO {
	    id: string;
	    environment: string;
	    kind: string;
	    status: string;
	    version: number;
	    generation: number;
	    digest: string;
	    startTime: string;
	
	    static createFrom(source: any = {}) {
	        return new DeploymentDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.environment = source["environment"];
	        this.kind = source["kind"];
	        this.status = source["status"];
	        this.version = source["version"];
	        this.generation = source["generation"];
	        this.digest = source["digest"];
	        this.startTime = source["startTime"];
	    }
	}
	export class VersionDTO {
	    number: number;
	    status: string;
	    digest: string;
	    publishTime: string;
	
	    static createFrom(source: any = {}) {
	        return new VersionDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.number = source["number"];
	        this.status = source["status"];
	        this.digest = source["digest"];
	        this.publishTime = source["publishTime"];
	    }
	}
	export class AgentDetailDTO {
	    agentId: string;
	    name: string;
	    versions: VersionDTO[];
	    deployments: DeploymentDTO[];
	    draftChanged: boolean;
	
	    static createFrom(source: any = {}) {
	        return new AgentDetailDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.agentId = source["agentId"];
	        this.name = source["name"];
	        this.versions = this.convertValues(source["versions"], VersionDTO);
	        this.deployments = this.convertValues(source["deployments"], DeploymentDTO);
	        this.draftChanged = source["draftChanged"];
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
	export class FleetStateDTO {
	    fleetId: string;
	    generation: number;
	    phase: string;
	    digest: string;
	    message: string;
	    inSync: boolean;
	
	    static createFrom(source: any = {}) {
	        return new FleetStateDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.fleetId = source["fleetId"];
	        this.generation = source["generation"];
	        this.phase = source["phase"];
	        this.digest = source["digest"];
	        this.message = source["message"];
	        this.inSync = source["inSync"];
	    }
	}
	export class CellDTO {
	    environment: string;
	    enabled: boolean;
	    deployed: boolean;
	    revoked: boolean;
	    version: number;
	    generation: number;
	    digest: string;
	    phase: string;
	    message: string;
	    sync: string;
	    health: string;
	    reason: string;
	    fleets: FleetStateDTO[];
	
	    static createFrom(source: any = {}) {
	        return new CellDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.environment = source["environment"];
	        this.enabled = source["enabled"];
	        this.deployed = source["deployed"];
	        this.revoked = source["revoked"];
	        this.version = source["version"];
	        this.generation = source["generation"];
	        this.digest = source["digest"];
	        this.phase = source["phase"];
	        this.message = source["message"];
	        this.sync = source["sync"];
	        this.health = source["health"];
	        this.reason = source["reason"];
	        this.fleets = this.convertValues(source["fleets"], FleetStateDTO);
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
	export class ConnectRequest {
	    name: string;
	    transport: string;
	    url: string;
	    token: string;
	
	    static createFrom(source: any = {}) {
	        return new ConnectRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.transport = source["transport"];
	        this.url = source["url"];
	        this.token = source["token"];
	    }
	}
	export class ControlConnection {
	    address: string;
	    token: string;
	    accountId: string;
	    caFile: string;
	
	    static createFrom(source: any = {}) {
	        return new ControlConnection(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.address = source["address"];
	        this.token = source["token"];
	        this.accountId = source["accountId"];
	        this.caFile = source["caFile"];
	    }
	}
	export class ControlInfo {
	    address: string;
	    accountId: string;
	    environments: string[];
	
	    static createFrom(source: any = {}) {
	        return new ControlInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.address = source["address"];
	        this.accountId = source["accountId"];
	        this.environments = source["environments"];
	    }
	}
	export class CountsDTO {
	    deployed: number;
	    notDeployed: number;
	    synced: number;
	    outOfSync: number;
	    unknown: number;
	    healthy: number;
	    progressing: number;
	    degraded: number;
	    agentsOutOfDate: number;
	    agents: number;
	
	    static createFrom(source: any = {}) {
	        return new CountsDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.deployed = source["deployed"];
	        this.notDeployed = source["notDeployed"];
	        this.synced = source["synced"];
	        this.outOfSync = source["outOfSync"];
	        this.unknown = source["unknown"];
	        this.healthy = source["healthy"];
	        this.progressing = source["progressing"];
	        this.degraded = source["degraded"];
	        this.agentsOutOfDate = source["agentsOutOfDate"];
	        this.agents = source["agents"];
	    }
	}
	export class DemoUser {
	    name: string;
	    token: string;
	
	    static createFrom(source: any = {}) {
	        return new DemoUser(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.token = source["token"];
	    }
	}
	
	export class EnvironmentDTO {
	    name: string;
	    type: string;
	    label: string;
	    enabled: boolean;
	
	    static createFrom(source: any = {}) {
	        return new EnvironmentDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.type = source["type"];
	        this.label = source["label"];
	        this.enabled = source["enabled"];
	    }
	}
	export class FleetCountsDTO {
	    fleets: number;
	    pools: number;
	    poolsOutOfSync: number;
	
	    static createFrom(source: any = {}) {
	        return new FleetCountsDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.fleets = source["fleets"];
	        this.pools = source["pools"];
	        this.poolsOutOfSync = source["poolsOutOfSync"];
	    }
	}
	export class PoolDTO {
	    name: string;
	    state: string;
	    generation: number;
	    observedGeneration: number;
	    replicasMin: number;
	    replicasMax: number;
	    readyReplicas: number;
	    inSync: boolean;
	
	    static createFrom(source: any = {}) {
	        return new PoolDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.state = source["state"];
	        this.generation = source["generation"];
	        this.observedGeneration = source["observedGeneration"];
	        this.replicasMin = source["replicasMin"];
	        this.replicasMax = source["replicasMax"];
	        this.readyReplicas = source["readyReplicas"];
	        this.inSync = source["inSync"];
	    }
	}
	export class FleetRowDTO {
	    id: string;
	    name: string;
	    class: string;
	    status: string;
	    outOfSync: boolean;
	    pools: PoolDTO[];
	
	    static createFrom(source: any = {}) {
	        return new FleetRowDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.class = source["class"];
	        this.status = source["status"];
	        this.outOfSync = source["outOfSync"];
	        this.pools = this.convertValues(source["pools"], PoolDTO);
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
	export class FleetOverviewDTO {
	    allowed: boolean;
	    reason: string;
	    fleets: FleetRowDTO[];
	    counts: FleetCountsDTO;
	
	    static createFrom(source: any = {}) {
	        return new FleetOverviewDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.allowed = source["allowed"];
	        this.reason = source["reason"];
	        this.fleets = this.convertValues(source["fleets"], FleetRowDTO);
	        this.counts = this.convertValues(source["counts"], FleetCountsDTO);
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
	
	
	export class RowDTO {
	    agentId: string;
	    name: string;
	    description: string;
	    latestVersion: number;
	    outOfDate: boolean;
	    cells: CellDTO[];
	
	    static createFrom(source: any = {}) {
	        return new RowDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.agentId = source["agentId"];
	        this.name = source["name"];
	        this.description = source["description"];
	        this.latestVersion = source["latestVersion"];
	        this.outOfDate = source["outOfDate"];
	        this.cells = this.convertValues(source["cells"], CellDTO);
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
	export class OverviewDTO {
	    accountId: string;
	    environments: EnvironmentDTO[];
	    agents: RowDTO[];
	    counts: CountsDTO;
	    at: string;
	
	    static createFrom(source: any = {}) {
	        return new OverviewDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.accountId = source["accountId"];
	        this.environments = this.convertValues(source["environments"], EnvironmentDTO);
	        this.agents = this.convertValues(source["agents"], RowDTO);
	        this.counts = this.convertValues(source["counts"], CountsDTO);
	        this.at = source["at"];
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
	
	export class PromotionDTO {
	    id: string;
	    agentId: string;
	    version: number;
	    from: string;
	    to: string;
	    state: string;
	    requiresApproval: boolean;
	    requestedBy: string;
	    failureReason: string;
	    createTime: string;
	
	    static createFrom(source: any = {}) {
	        return new PromotionDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.agentId = source["agentId"];
	        this.version = source["version"];
	        this.from = source["from"];
	        this.to = source["to"];
	        this.state = source["state"];
	        this.requiresApproval = source["requiresApproval"];
	        this.requestedBy = source["requestedBy"];
	        this.failureReason = source["failureReason"];
	        this.createTime = source["createTime"];
	    }
	}
	
	export class ServerInfo {
	    mode: string;
	    error: string;
	    webSocketUrl: string;
	    grpcAddr: string;
	    sseUrl: string;
	    users: DemoUser[];
	
	    static createFrom(source: any = {}) {
	        return new ServerInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.mode = source["mode"];
	        this.error = source["error"];
	        this.webSocketUrl = source["webSocketUrl"];
	        this.grpcAddr = source["grpcAddr"];
	        this.sseUrl = source["sseUrl"];
	        this.users = this.convertValues(source["users"], DemoUser);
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
	export class SessionInfo {
	    id: string;
	    name: string;
	    transport: string;
	    principal: string;
	
	    static createFrom(source: any = {}) {
	        return new SessionInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.transport = source["transport"];
	        this.principal = source["principal"];
	    }
	}
	
	export class VoiceInfo {
	    id: string;
	    room: string;
	    livekitUrl: string;
	    userToken: string;
	
	    static createFrom(source: any = {}) {
	        return new VoiceInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.room = source["room"];
	        this.livekitUrl = source["livekitUrl"];
	        this.userToken = source["userToken"];
	    }
	}

}

export namespace protocol {
	
	export class Error {
	    code: string;
	    message?: string;
	    retryable?: boolean;
	    retry_after_ms?: number;
	    successor?: string;
	
	    static createFrom(source: any = {}) {
	        return new Error(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.code = source["code"];
	        this.message = source["message"];
	        this.retryable = source["retryable"];
	        this.retry_after_ms = source["retry_after_ms"];
	        this.successor = source["successor"];
	    }
	}
	export class FrameRef {
	    projection_id: string;
	    sequence: number;
	
	    static createFrom(source: any = {}) {
	        return new FrameRef(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.projection_id = source["projection_id"];
	        this.sequence = source["sequence"];
	    }
	}
	export class Receipt {
	    receipt_id: string;
	    command_id: string;
	    conversation_id?: string;
	    disposition: string;
	    events?: string[];
	    frames?: FrameRef[];
	    error?: Error;
	
	    static createFrom(source: any = {}) {
	        return new Receipt(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.receipt_id = source["receipt_id"];
	        this.command_id = source["command_id"];
	        this.conversation_id = source["conversation_id"];
	        this.disposition = source["disposition"];
	        this.events = source["events"];
	        this.frames = this.convertValues(source["frames"], FrameRef);
	        this.error = this.convertValues(source["error"], Error);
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

}

