import { useEffect, useState } from "react";
import { useNavigate } from "react-router-dom";
import { Server, LogOut } from "lucide-react";
import { Button } from "@/components/ui/button";
import { getConnectionState, type ConnectionState } from "@/lib/desktopBridge";
import { signOutAndDisconnect } from "@/lib/session";

export default function DesktopServerBar() {
  const navigate = useNavigate();
  const [conn, setConn] = useState<ConnectionState | null>(null);

  useEffect(() => {
    void getConnectionState().then(setConn);
  }, []);

  if (!conn?.connected) return null;

  const handleSwitch = async () => {
    const ok = await signOutAndDisconnect();
    if (!ok) navigate("/connect", { replace: true });
  };

  return (
    <div className="flex items-center justify-between gap-3 border-b border-border bg-card/80 px-4 py-1.5 text-xs">
      <div className="flex items-center gap-2 min-w-0">
        <Server className="size-3.5 text-primary shrink-0" />
        <span className="font-medium truncate">{conn.profileName}</span>
        <span className="text-muted-foreground font-mono truncate">{conn.serverUrl}</span>
      </div>
      <Button type="button" variant="ghost" size="sm" className="h-6 px-2 text-xs" onClick={() => void handleSwitch()}>
        <LogOut className="mr-1 size-3" />
        Switch Server
      </Button>
    </div>
  );
}
