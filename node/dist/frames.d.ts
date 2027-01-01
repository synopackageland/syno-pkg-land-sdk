export type Frame = RuntimeHello | AppHello | Call | Cancel | Svc | SvcResult | Result | Batch;
export type Method = string;
export type Id = string;
export interface RuntimeHello {
    t: "hello";
    /**
     * @minItems 1
     */
    versions: [number, ...number[]];
    batch?: 1;
}
export interface AppHello {
    t: "hello";
    version: number;
    sdk: string;
    methods: Method[];
    batch?: 1;
}
export interface Call {
    t: "call";
    id: Id;
    method: Method;
    params: unknown;
    ctx: CallContext;
}
export interface CallContext {
    user: string;
    admin: boolean;
    locale: string;
    request_id: string;
    deadline_ms: number;
    ref?: string;
    on_behalf?: {
        via: string;
        actor: string;
        ref?: string;
    };
}
export interface Cancel {
    t: "cancel";
    id: Id;
    reason: "deadline" | "canceled";
}
export interface Svc {
    t: "svc";
    id: Id;
    op: string;
    params: unknown;
    batch_id?: number;
}
export interface SvcResult {
    t: "svc_result";
    id: Id;
    ok: boolean;
    result?: unknown;
    error?: SvcError;
}
export interface SvcError {
    code: string;
    message: string;
}
export interface Result {
    t: "result";
    id?: Id;
    ok: boolean;
    data?: unknown;
    error?: ResultError;
}
export interface ResultError {
    code: string;
    message: string;
    ref?: string;
}
export interface Batch {
    t: "batch";
    v: 1;
    /**
     * @minItems 1
     * @maxItems 8
     */
    calls: [Call] | [Call, Call] | [Call, Call, Call] | [Call, Call, Call, Call] | [Call, Call, Call, Call, Call] | [Call, Call, Call, Call, Call, Call] | [Call, Call, Call, Call, Call, Call, Call] | [Call, Call, Call, Call, Call, Call, Call, Call];
}
