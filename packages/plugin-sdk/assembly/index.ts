// @halyard/plugin-sdk: write Halyard plugins (ABI halyard.plugin/v1) in
// AssemblyScript. A plugin's entry file re-exports the ABI functions and
// registers its methods at top level:
//
//   import { handle, host, quote } from "@halyard/plugin-sdk/assembly";
//   export { halyard_abi, halyard_alloc, halyard_call, halyardAbort } from "@halyard/plugin-sdk/assembly";
//   handle("hook", (params: string): string => {
//     host("log", `{"message":${quote("transfer: " + params)}}`);
//     return "null";
//   });
//
// The SDK is not published to npm. A package in this repository's workspace
// depends on "@halyard/plugin-sdk": "workspace:*" and imports it as above;
// elsewhere, import "<checkout>/packages/plugin-sdk/assembly/index" by
// relative path. Build with the abort handler redirected into the module
// (the host provides no env imports): --use
// abort=~lib/@halyard/plugin-sdk/assembly/index/halyardAbort for the package
// import, --use abort=<the same relative path>/halyardAbort for a path. Params and results are JSON text; parse them with a JSON
// library such as json-as, or by hand for small shapes.

/** A method: JSON params in, JSON result out. Call fail() to answer an error. */
export type Handler = (params: string) => string;

const methods = new Map<string, Handler>();
let failure: string | null = null;
let last = new ArrayBuffer(0); // the response the host is reading (kept alive here)

/** Registers h for method. */
export function handle(method: string, h: Handler): void {
  methods.set(method, h);
}

/** Makes the current method answer an error; return its result from the handler. */
export function fail(message: string): string {
  failure = message;
  return "null";
}

/** quote returns s as a JSON string. */
export function quote(s: string): string {
  let out = '"';
  for (let i = 0; i < s.length; i++) {
    const c = s.charCodeAt(i);
    if (c == 0x22) out += '\\"';
    else if (c == 0x5c) out += "\\\\";
    else if (c == 0x0a) out += "\\n";
    else if (c == 0x0d) out += "\\r";
    else if (c == 0x09) out += "\\t";
    else if (c < 0x20) out += "\\u00" + (c < 0x10 ? "0" : "") + c.toString(16);
    else out += String.fromCharCode(c);
  }
  return out + '"';
}

function unquote(s: string): string {
  // Enough for the host's error messages: \" \\ \n \t.
  return s.replaceAll('\\"', '"').replaceAll("\\n", "\n").replaceAll("\\t", "\t").replaceAll("\\\\", "\\");
}

export function halyard_abi(): i32 {
  return 1;
}

export function halyard_alloc(size: i32): i32 {
  return <i32>__pin(changetype<usize>(new ArrayBuffer(size)));
}

// The host sends exactly {"method":"<name>"} or {"method":"<name>","params":<json>}.
const METHOD = '{"method":"';
const PARAMS = '","params":';

export function halyard_call(ptr: i32, len: i32): i64 {
  const req = String.UTF8.decodeUnsafe(<usize>ptr, <usize>len);
  __unpin(<usize>ptr);
  let out: string;
  if (!req.startsWith(METHOD)) {
    out = '{"error":"malformed request"}';
  } else {
    const end = req.indexOf('"', METHOD.length);
    const method = req.substring(METHOD.length, end);
    const params = req.startsWith(PARAMS, end) ? req.substring(end + PARAMS.length, req.length - 1) : "null";
    if (method == "halyard.methods") {
      const names = methods.keys();
      let list = '"halyard.methods"';
      for (let i = 0; i < names.length; i++) list += "," + quote(names[i]);
      out = '{"result":[' + list + "]}";
    } else if (!methods.has(method)) {
      out = '{"error":' + quote("unknown method " + method) + "}";
    } else {
      failure = null;
      const result = methods.get(method)(params);
      const f = failure;
      out = f !== null ? '{"error":' + quote(f) + "}" : '{"result":' + result + "}";
    }
  }
  last = String.UTF8.encode(out);
  return (<i64>changetype<usize>(last) << 32) | <i64>last.byteLength;
}

/** Called on unrecoverable errors (--use abort=.../halyardAbort): the host sees a trap. */
export function halyardAbort(message: usize, fileName: usize, line: u32, column: u32): void {
  unreachable();
}

@external("halyard", "host_call")
declare function host_call(ptr: usize, len: i32): i32;

@external("halyard", "host_result")
declare function host_result(ptr: usize): void;

/** What a host method answered: ok and result (JSON), or error. */
export class HostResult {
  constructor(public ok: bool, public result: string, public error: string) {}
}

/** host calls a host method (it must be allowed by the plugin's approved capabilities). */
export function host(method: string, params: string): HostResult {
  const req = String.UTF8.encode('{"method":' + quote(method) + ',"params":' + params + "}");
  const n = host_call(changetype<usize>(req), req.byteLength);
  const buf = new ArrayBuffer(n);
  if (n > 0) host_result(changetype<usize>(buf));
  const res = String.UTF8.decode(buf);
  if (res.startsWith('{"error":"')) return new HostResult(false, "", unquote(res.substring(10, res.length - 2)));
  if (res.startsWith('{"result":')) return new HostResult(true, res.substring(10, res.length - 1), "");
  return new HostResult(false, "", "malformed host response");
}
