import { registerFragment } from "@/lib/i18n";
import { enAgents } from "@/lib/i18n/fragments/en.agents";
import { enGenerate } from "@/lib/i18n/fragments/en.generate";
registerFragment(enAgents);
registerFragment(enGenerate);
import { useParams } from "react-router-dom";
import { Banner } from "@/components/ui/banner";
import { PageContainer } from "@/components/ui/page-container";
import { TriangleAlert } from "lucide-react";
import { useI18n } from "@/lib/i18n";
import { useRemoteDesktop } from "./components/useRemoteDesktop";
import RdpToolbar from "./components/RdpToolbar";
import RdpStage from "./components/RdpStage";
import RdpStatusCards from "./components/RdpStatusCards";
import RdpClipboard from "./components/RdpClipboard";
import RdpMessage from "./components/RdpMessage";
import RdpKeys from "./components/RdpKeys";
import RdpKeywordWatch from "./components/RdpKeywordWatch";
import RdpControl from "./components/RdpControl";
import RdpAudio from "./components/RdpAudio";

export default function RemoteDesktopPage() {
  const { t } = useI18n();
  const params = useParams();
  const rawId = params.id as string | string[];
  const id = Array.isArray(rawId) ? rawId[0] : rawId || "";

  const rdp = useRemoteDesktop(id);

  return (
    <PageContainer variant="workspace" className="h-full">
      <RdpToolbar
        t={t}
        agentId={id}
        nativeWidth={rdp.liveActive ? rdp.liveWidth : rdp.nativeWidth}
        nativeHeight={rdp.liveActive ? rdp.liveHeight : rdp.nativeHeight}
        resolutions={rdp.RESOLUTIONS}
        resolution={rdp.resolution}
        setResolution={rdp.setResolution}
        mode={rdp.mode}
        setMode={rdp.setMode}
        livePresets={rdp.livePresets}
        livePreset={rdp.livePreset}
        setLivePreset={rdp.setLivePreset}
        displays={rdp.displays}
        selectedDisplay={rdp.selectedDisplay}
        onSelectDisplay={rdp.selectDisplay}
        onRefreshDisplays={rdp.requestDisplays}
        videoSource={rdp.videoSource}
        onSelectVideoSource={rdp.setVideoSource}
        videoDevices={rdp.videoDevices}
        webcamDevice={rdp.webcamDevice}
        onSelectWebcamDevice={rdp.setWebcamDevice}
        onRefreshVideoDevices={rdp.requestVideoDevices}
        differential={rdp.differential}
        onToggleDifferential={rdp.toggleDifferential}
        hideTargetCursor={rdp.hideTargetCursor}
        onToggleHideTargetCursor={rdp.toggleHideTargetCursor}
        regionOn={rdp.regionOn}
        onToggleRegion={rdp.toggleRegion}
        active={rdp.sessionActive}
        isFullscreen={rdp.isFullscreen}
        onToggleFullscreen={() => void rdp.toggleFullscreen()}
        versionBlocked={rdp.versionBlocked}
        onStart={rdp.handleStart}
        onStop={rdp.handleStop}
      />
      <div className="flex min-h-0 flex-1 flex-col gap-3 px-(--page-pad-x) py-(--page-pad-y)">
        <Banner tone="warning" icon={<TriangleAlert className="size-4" />} className="items-start">
          <div className="font-semibold">{t("agents.rdp_experimental_title")}</div>
          <div className="text-xs text-muted-foreground">{t("agents.rdp_experimental_desc")}</div>
        </Banner>
        <div className="flex min-h-0 flex-1 flex-col">
          <RdpStage
            t={t}
            status={rdp.status}
            inputEnabled={rdp.inputEnabled}
            live={rdp.liveActive}
            liveMode={rdp.mode === "live"}
            lastUpdate={rdp.lastUpdate}
            wsLive={rdp.wsLive}
            screenData={rdp.screenData}
            liveError={rdp.liveError}
            liveInputError={rdp.liveInputError}
            qualityError={rdp.qualityError}
            qualityNotice={rdp.qualityNotice}
            stats={rdp.liveStats}
            pointerUnavailable={!rdp.inputCapabilities.pointer}
            isFullscreen={rdp.isFullscreen}
            onExitFullscreen={() => void rdp.toggleFullscreen()}
            onStop={rdp.handleStop}
            nativeWidth={rdp.nativeWidth}
            nativeHeight={rdp.nativeHeight}
            mouseX={rdp.mouseX}
            mouseY={rdp.mouseY}
            showCursor={rdp.showCursor}
            containerRef={rdp.containerRef}
            imgRef={rdp.imgRef}
            videoRef={rdp.liveVideoRef}
            regionCanvasRef={rdp.regionCanvasRef}
            regionOn={rdp.regionOn}
            cameraView={rdp.videoSource === "webcam"}
            regionError={rdp.regionError}
            tileFrame={rdp.tileFrame}
            onImageLoad={(w, h) => { rdp.setNativeWidth(w); rdp.setNativeHeight(h); }}
            onVideoPlaying={rdp.markLivePlaying}
            onClick={(e) => void rdp.handleClick(e)}
            onContextMenu={rdp.handleContextMenu}
            onMouseDown={rdp.handleMouseDown}
            onPointerDown={rdp.handlePointerDown}
            onPointerMove={rdp.handlePointerMove}
            onPointerUp={rdp.handlePointerUp}
            onPointerCancel={rdp.handlePointerCancel}
            onLostPointerCapture={rdp.handleLostPointerCapture}
            onWheel={rdp.handleWheel}
            onMouseLeave={rdp.hideCursor}
          />

          <RdpStatusCards t={t} monitoring={rdp.monitoring} />
          {rdp.liveActive && (
            <div className="mt-3">
              <RdpClipboard
                t={t}
                clipboard={rdp.clipboard}
                error={rdp.clipboardError}
                onRead={rdp.requestClipboard}
                onCopyToLocal={() => void rdp.copyClipboardToLocal()}
                onPasteLocal={() => void rdp.pasteLocalClipboard()}
                onSendText={rdp.pushClipboard}
                history={rdp.clipboardHistory}
                onRequestHistory={rdp.requestClipboardHistory}
                onLoadHistory={rdp.loadHistoryItem}
              />
              <RdpMessage t={t} status={rdp.messageStatus} onSend={rdp.sendMessage} />
              <RdpKeys t={t} enabled={rdp.keysOn} feed={rdp.keysFeed} onToggle={rdp.toggleKeys} />
              <RdpKeywordWatch
                t={t}
                enabled={rdp.keywordWatchOn}
                alerts={rdp.keywordAlerts}
                onConfigure={rdp.configureKeywordWatch}
              />
              <RdpAudio
                t={t}
                enabled={rdp.audioOn}
                muted={rdp.audioMuted}
                volume={rdp.audioVolume}
                error={rdp.audioError}
                mode={rdp.audioMode}
                device={rdp.audioDevice}
                source={rdp.audioSource}
                quality={rdp.audioQuality}
                onQuality={rdp.selectAudioQuality}
                devices={rdp.audioDevices}
                onRefresh={(mode, force) => rdp.requestAudioDevices(mode, force)}
                audioRef={rdp.audioRef}
                onToggle={rdp.toggleAudio}
                onSource={rdp.selectAudioSource}
                onMute={rdp.setAudioMuted}
                onVolume={rdp.setAudioVolume}
              />
              <div className="mt-2">
                <RdpControl
                  t={t}
                  control={rdp.control}
                  onTake={() => void rdp.takeControl()}
                  onRelease={() => void rdp.releaseControl()}
                />
              </div>
            </div>
          )}
        </div>
      </div>
    </PageContainer>
  );
}
