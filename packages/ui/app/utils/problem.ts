// What to tell a person about an error. The engine, the server and the
// browser word theirs for whoever fixes them ("no transport path reached the
// peer"); this picks what happened and what to do about it, in
// locales/en.json under "problem". The original stays under Details
// (components/ErrorMessage.vue). First match wins.
// ponytail: matches on wording; error codes from the engine if this drifts.
const KINDS: [RegExp, string][] = [
  [/^cannot reach (?!the Halyard server)/i, "unreachable"], // lists each way it tried, a server's too
  [/wrong password for the ZIP/i, "password"],
  [/no space left|disk (is )?full|not enough space|quota ?exceeded/i, "space"],
  [/update: .*(signature|signed|match|key)|release signature/i, "updateUnsafe"],
  [/looks like 17-|is not a code/i, "codeFormat"],
  [/code not found|wrong code|(code|ticket) or ticket (expired|already used)|code .*expired/i, "code"],
  [/drop does not exist|lost this drop|drop .*expired/i, "linkGone"],
  [/complete drop link|not a drop (link|URL)|drop link|wrong link key/i, "linkBroken"],
  [/sealed to (one|another) device/i, "linkOther"],
  [/halyard ticket|(malformed|invalid) ticket|(pairing|receive) link|halyard:\/\//i, "linkBad"],
  [/unfinished upload|upload is gone/i, "uploadGone"],
  [/cannot store drops|block.* site storage/i, "noStorage"],
  [/needs? a server/i, "noServer"],
  [/unauthori[sz]ed|(invalid|wrong|bad) .*token|status 401|\b401\b/i, "serverRefused"],
  [/too many|rate.?limit|per day|one (speed )?test|\b429\b/i, "tooMany"],
  [/(cannot|can't) reach the Halyard server|rendezvous:|relay: https|closed by the server|websocket|failed to fetch|networkerror/i, "server"],
  [/declined/i, "declined"],
  [/source file changed|changed during/i, "changed"],
  [/conflict policies/i, "syncPolicy"],
  [/no sync pair/i, "syncMissing"],
  [/sync is turned off/i, "syncOff"],
  [/grant (expired|revoked|not found)/i, "shareEnded"],
  [/unsupported (drop )?version|handshake: unsupported/i, "version"],
  [/session is unencrypted|without encryption|encryption mode mismatch/i, "unencrypted"],
  [/receive on port|address already in use|already running in|engine did not start|\blocked\b/i, "busy"],
  [/permission den|access is denied|not permitted/i, "denied"],
  [/no such file|cannot find the (file|path)|shared it is gone/i, "missing"],
  [/identity does not match|(session )?authentication failed|peer signature|not sent by the connected device/i, "identity"],
  [/does not decrypt|failed authentication|verif|damaged|merkle|invalid offer|malformed/i, "damaged"],
  [/no (transport|direct) path|can't be reached|could not reach|cannot reach|unreachable|no endpoint|no answer|did not (answer|connect)|no connection|was not found on|no paired peer|WebRTC|connection refused|no route to host/i, "unreachable"],
  [/connection (was )?(closed|lost|failed|reset)|out of step|time(d)? ?out|deadline exceeded|no recent network activity|unexpected eof/i, "lost"],
];

/** The key under "problem" for error; "unknown" when nothing fits. */
export const problemOf = (error: string): string => KINDS.find(([re]) => re.test(error))?.[1] ?? "unknown";
export const PROBLEMS = [...new Set(KINDS.map(([, k]) => k)), "unknown"];
