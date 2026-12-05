import { describe, expect, it } from "vitest";
import {
  agentIdentityTitle,
  defaultInterpreter,
  decodeShellWhitespace,
  isKnownOs,
  operatorErrorText,
  pickAgentField,
  sessionPromptLabel,
} from "./shell-ui";

describe("shell-ui", () => {
  it("picks the default interpreter by OS", () => {
    expect(defaultInterpreter("windows")).toBe("cmd.exe");
    expect(defaultInterpreter("linux")).toBe("/bin/sh");
  });

  it("builds an operator prompt from host/user/interpreter", () => {
    expect(sessionPromptLabel({ osType: "windows", hostname: "PC", username: "alice" })).toBe("PC\\alice>");
    expect(sessionPromptLabel({ osType: "windows", hostname: "PC", interpreter: "powershell.exe" })).toBe("PS PC>");
    expect(sessionPromptLabel({ osType: "linux", hostname: "box", username: "root" })).toBe("root@box$");
    expect(sessionPromptLabel({ osType: "windows" })).toBe("agent>");
  });

  it("does not dress an unknown-OS agent up as a Windows shell", () => {
    expect(isKnownOs("windows")).toBe(true);
    expect(isKnownOs("linux")).toBe(true);
    expect(isKnownOs("")).toBe(false);
    expect(isKnownOs(undefined)).toBe(false);

    // No interpreter is invented.
    expect(defaultInterpreter("")).toBe("");
    expect(defaultInterpreter(undefined)).toBe("");

    // The prompt follows the interpreter actually in use, not a guessed OS.
    expect(sessionPromptLabel({ osType: "", hostname: "PC", username: "alice" })).toBe("PC>");
    expect(sessionPromptLabel({ osType: "", hostname: "box", username: "root" })).toBe("box>");
    expect(sessionPromptLabel({ osType: "", hostname: "box", interpreter: "/bin/bash" })).toBe("root@box$");
    expect(sessionPromptLabel({ osType: "", hostname: "box", interpreter: "cmd.exe" })).toBe("box>");
    expect(sessionPromptLabel({ osType: "", hostname: "box", interpreter: "powershell.exe" })).toBe("PS box>");
  });

  it("formats identity and agent fields", () => {
    expect(agentIdentityTitle("HOST", "bob", "uuid")).toBe("HOST · bob");
    expect(agentIdentityTitle("", "", "47fe7bd2-aaaa")).toBe("47fe7bd2");
    expect(pickAgentField({ Hostname: "X", hostname: "y" }, "hostname", "Hostname")).toBe("y");
    expect(pickAgentField({ Hostname: "X" }, "hostname", "Hostname")).toBe("X");
  });

  it("hides at-rest ciphertext from the operator", () => {
    expect(operatorErrorText("FC2ENC:abcd", "failed")).toBe("failed");
    expect(operatorErrorText("access denied", "failed")).toBe("access denied");
    expect(operatorErrorText(undefined, "failed")).toBe("failed");
  });

  it("restores encoded whitespace without decoding arbitrary HTML", () => {
    expect(decodeShellWhitespace("A&#x20;B&#32;C&nbsp;D")).toBe("A B C D");
    expect(decodeShellWhitespace("&lt;script&gt;&#65;")).toBe("&lt;script&gt;&#65;");
  });
});
