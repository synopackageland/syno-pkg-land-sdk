import type { Writable } from 'node:stream';
/** A line is at most this many bytes, newline included; a longer one ends in " cut=1". */
export declare const MAX_LINE = 1024;
/** Identical failures within this window fold into the first line. */
export declare const FOLD_WINDOW_MS = 60000;
/** At most this many faults fold at a time. */
export declare const FOLD_KEYS = 128;
/** A folded line lists at most this many other numbers in refs=. */
export declare const MAX_FOLD_REFS = 4;
/** The header that carries a number between trusted processes. */
export declare const REF_HEADER = "X-Spl-Log-Ref";
/** Categories stay on this long after an administrator switches them on. */
export declare const DETAIL_DURATION_MS: number;
/** The bytes one switch-on may write. */
export declare const DEFAULT_DETAIL_BYTES: number;
/** At most this many categories. */
export declare const MAX_CATEGORIES = 16;
/** Standard detail category ids; the administrator panel labels them. */
export declare const DEBUG = "debug";
export declare const PERFORMANCE = "perf";
export declare const DATABASE = "db";
export declare const OUTBOUND = "outbound";
export declare const AI = "ai";
/** Summary pairs: counts, durations, ids and codes only, never user content. */
export type Pairs = Readonly<Record<string, unknown>>;
type Level = 'ERROR' | 'WARN' | 'INFO' | 'DETAIL';
/** For tests: a fixed clock in milliseconds; undefined goes back to Date.now. */
export declare function setClock(fn?: () => number): void;
/** Whether s is written as it is: 1 to 64 characters from [A-Za-z0-9._:/@+,-]; anything else is written as "?". */
export declare function isToken(s: string): boolean;
export declare function validKey(k: string): boolean;
export declare function validCause(s: string): boolean;
/** For tests and the shared vectors: one line as it is written, without its newline. */
export declare function formatLine(at: number, level: Level, event: string, pairs: ReadonlyArray<readonly [string, unknown]>): string;
/** server.log moves to server.log.1 past this size (one old file). */
export declare const MAX_LOG_FILE: number;
/** The directory whose server.log also gets every line; the SDK's Compose plan sets it. */
export declare const KEEP_ENV = "SYNOPKGLAND_SERVERLOG_KEEP";
/** For tests: also append to <dir>/server.log; undefined goes back to SYNOPKGLAND_SERVERLOG_KEEP. */
export declare function setKeep(dir?: string): void;
/** For tests: open server.log without O_NONBLOCK, so a FIFO there blocks like a disk that does not answer. */
export declare function setKeepBlocking(on: boolean): void;
/** For tests: lines whose kept-file copy was dropped since the last note. */
export declare function keepDroppedLines(): number;
/** Sends lines to stream instead of stderr; undefined goes back to stderr. For tests. */
export declare function setOutput(stream?: Writable): void;
/** Lines dropped because the output was full, since the last note. */
export declare function droppedLines(): number;
/**
 * Writes the folded lines that are still open. With ms it also resolves once
 * the queued lines are written, at most ms later (as drained(ms)): a process
 * that ends without its 'exit' event (a worker killed by its parent) awaits
 * it first. stopped() calls it.
 */
export declare function flush(): void;
export declare function flush(ms: number): Promise<void>;
/** A fresh error number: two groups of four from Crockford's base 32, 40 random bits. */
export declare function newRef(): string;
/** The number when s has exactly the format newRef makes, else undefined. Only for a trusted caller's value, never a browser's. */
export declare function parseRef(s: unknown): string | undefined;
/** Runs fn with ref as the number of every line it writes (also after awaits). An invalid ref is ignored. */
export declare function withRef<T>(ref: string | undefined, fn: () => T): T;
/**
 * The number of the surrounding withRef, else ''. Inside a handler of the App
 * class it is the request's number, which the browser gets with an error.
 */
export declare function refOf(): string;
/**
 * Whether failed() wrote (or folded) a line with ref, the number of its
 * surrounding withRef, in this process. The App class asks it so the runtime
 * writes no second line for the call.
 */
export declare function loggedFailure(ref: string): boolean;
/**
 * Attaches a safe cause to err for its failure line: 1 to 40 characters from
 * [a-z0-9_.-] naming a class, never a value ("db.locked", "stt.upstream").
 * An invalid cause becomes "app". Returns err.
 */
export declare function cause<T>(err: T, c: string): T;
/**
 * The cause written for err: the one cause() attached (anywhere in its
 * .cause chain), else a class from its type and code, never its text:
 * "canceled", "deadline", an errno name ("enospc", "econnrefused"),
 * "errno", "net", "net_timeout", "eof", "json"; else "error". '' for none.
 */
export declare function causeOf(err: unknown): string;
/**
 * Writes a request failure line for a server that answers through its own
 * protocol (an aiohttp or Node web server behind the gateway): op is the
 * method ("" written as "-"), code the error code, errOrCause a cause token
 * or an error (its class). It uses refOf() or the number of the identical
 * line folding now or a fresh one, folds like Go's, and returns the number
 * for the error body.
 */
export declare function failed(op: string, code: string, errOrCause?: unknown): string;
/** The failure line of a job or other work outside a request; repeats fold. Returns the number. */
export declare function jobFailed(job: string, err: unknown): string;
/** One INFO line when a job works again after failures. */
export declare function jobRecovered(job: string, downMs: number, failures: number): void;
/** The one summary line when a large job ends: its duration and pairs such as {files: 1200}. */
export declare function jobFinished(job: string, ms: number, pairs?: Pairs): void;
/**
 * One always-on WARN line for an action made of many quick steps that took
 * longer than the App's own limit in total. Repeats of op fold. Returns the
 * number.
 */
export declare function slowAction(op: string, ms: number, pairs?: Pairs): string;
/** One line when something works again after a fault: what (a token), how long it was down, after how many failures. */
export declare function recovered(what: string, downMs: number, failures: number): void;
/** Names the program in its start and stop lines (prog=). */
export interface ServiceOptions {
    /** A token such as "agent", for an App with more than one program (two services in one container). */
    program?: string;
}
/**
 * The one success line of a service start. An App with more than one program
 * names this one: started(VERSION, {program: 'agent'}) writes prog=agent,
 * and stopped() names it too.
 */
export declare function started(version: string, opts?: ServiceOptions): void;
/**
 * Writes the open folded lines and the stop line, then waits (at most 2 s)
 * until the output has taken them. The line names opts.program, else the one
 * started() was given.
 */
export declare function stopped(reason: string, opts?: ServiceOptions): Promise<void>;
/** Resolves once the queued lines are written, at most ms later. */
export declare function drained(ms: number): Promise<void>;
export interface CategorySpec {
    /** [a-z][a-z0-9_]{0,23}; the standard ids where they fit. */
    id: string;
    /** UI locale to checkbox label; "en" is required for an id that is not standard. */
    label?: Readonly<Record<string, string>>;
}
interface State {
    on: string[];
    until: number;
    boot: string;
    gen: string;
    used: number;
}
/** Reads detail.json as Go does; anything invalid is all off. */
export declare function parseState(raw: string | undefined): State;
/** One declared category. on is one property read. */
export declare class Detail {
    readonly id: string;
    private readonly details;
    /** Whether the category is switched on. Guard each line with it. */
    on: boolean;
    constructor(id: string, details: Details);
    /**
     * Writes one DETAIL line "<id>.<event>" with refOf() and the pairs, when on.
     * Pass counts, durations, ids and codes only.
     */
    line(event: string, pairs?: Pairs): void;
}
/** An App's declared categories; they follow <dir>/detail.json. */
export declare class Details {
    private readonly list;
    private readonly byId;
    private dir;
    private boot;
    private sig;
    private cur;
    private base;
    private used;
    private offGen;
    private wasOn;
    private timer;
    private checking;
    byteLimit: number;
    constructor(categories: readonly CategorySpec[]);
    /** The declared category id; an undeclared id throws. */
    category(id: string): Detail;
    /**
     * Follows <dir>/detail.json: a stat every two seconds off the event loop,
     * a read only when it changed. Without dir it uses
     * SYNOPKGLAND_SERVERLOG_DIR; without either the categories stay off.
     * Resolves after the first read.
     */
    open(dir?: string | undefined): Promise<void>;
    /** Stops following the file. */
    close(): void;
    /** For tests and the shared vectors: the boot id this process compares with. */
    setBoot(boot: string): void;
    /** Reads the file when it changed and switches off what ran out. */
    check(): Promise<void>;
    /** Makes s the state of this process. For tests: applies a state without a file. */
    apply(s: State): void;
    private offReason;
    private evaluate;
    /** @internal Adds the bytes of one detail line; switches off here at the limit. */
    count(n: number): void;
}
/** Declares the App's detail categories once, at startup; a mistake throws. */
export declare function declare(categories: readonly CategorySpec[]): Details;
/** For tests: forgets open folds. */
export declare function reset(): void;
export {};
