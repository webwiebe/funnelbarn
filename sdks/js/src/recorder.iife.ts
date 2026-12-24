/**
 * Entry point of sdk-recorder.js, the file sdk.js adds to a page when a
 * recording starts. It only exposes rrweb's record function.
 */
import { record } from "rrweb";

window.__funnelbarnRecord = record;
