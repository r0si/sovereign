/** Session-end reasons that permit one automatic reconnect attempt. */
export function isRecoverableSessionEnd(reason: string): boolean {
  switch (reason) {
    case "peer_timeout":
    case "agent_closed":
    case "operator_closed":
      return true;
    default:
      return false;
  }
}

/** Whether a transport failure should schedule the one allowed reconnect. */
export function shouldAutoReconnect(input: {
  recoverable: boolean;
  attempted: boolean;
  stopping: boolean;
}): boolean {
  return input.recoverable && !input.attempted && !input.stopping;
}
