package syncengine

import (
	"context"

	"github.com/opensave/opensave/internal/delta"
	"github.com/opensave/opensave/internal/store"
)

// Peer identifies a sync counterpart. Address "relay" (or IsWan) means the
// peer is reachable only through the WAN relay.
type Peer struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Address string `json:"address"`
	Port    int    `json:"port"`
	IsWan   bool   `json:"isWan"`
}

// Wan reports whether traffic to this peer goes through the relay.
func (p Peer) Wan() bool { return p.IsWan || p.Address == "relay" }

// SnapshotInfo is the lightweight snapshot metadata exchanged in manifest
// responses.
type SnapshotInfo struct {
	ID        string `json:"id"`
	Timestamp string `json:"timestamp"`
	Comment   string `json:"comment"`
}

// ProtoMultiRoot is the protocol revision at which a peer understands games
// with more than one save location.
const ProtoMultiRoot = 1

// ManifestResponse is what a peer returns for a manifest request.
type ManifestResponse struct {
	Manifest     delta.Manifest `json:"manifest"`
	ActiveBranch string         `json:"activeBranch"`
	// BranchSince is when the game was switched to it (branches.go). Absent
	// from a peer that predates it.
	BranchSince    *int64        `json:"branchSince,omitempty"`
	LatestSnapshot *SnapshotInfo `json:"latestSnapshot"`

	// Proto is the responder's sync protocol revision, absent (zero) on every
	// build that predates it.
	//
	// This is the capability gate, and it deliberately is not a version
	// string. A version tells you what a peer is; this arrives with the
	// answer itself and tells you what it understood. That matters here
	// because the block and delete requests carry a root name in a field an
	// older peer simply ignores — it would then serve the file from the
	// PRIMARY location instead, and this side would write another location's
	// contents over the save folder. Asking only peers that answered with a
	// proto is what stops that.
	Proto int `json:"proto,omitempty"`

	// RootMappedMs is the serving device's root generation. A pulling peer
	// must echo this value; device-local timestamps are not comparable.
	RootMappedMs map[string]int64 `json:"rootMappedMs,omitempty"`

	// DeletionConfirmed says a save location that is empty on the responder
	// was emptied on purpose: someone there answered "delete them on the
	// other devices too", or the emptying came from a device where someone
	// did (see hold.go). Without it an empty location is not taken as every
	// file in it deleted — see emptiedUnconfirmed.
	DeletionConfirmed bool `json:"deletionConfirmed,omitempty"`

	// HeldYours answers ManifestQuery.Held: a snapshot here holds exactly the
	// asker's files (heldstate.go). Absent from a peer that predates it.
	HeldYours bool `json:"heldYours,omitempty"`

	// Agreed is what the responder last agreed on with the asker, by location,
	// and the states it has held since (behind.go). Absent from a peer that
	// predates it.
	Agreed map[string]Agreed `json:"agreed,omitempty"`

	// TakesDeletions says the responder can be given the files it is to delete
	// with the save, in ToDelete, by location, when it asks for it
	// (handover.go). Absent from a peer that predates it, which is sent a
	// request for each.
	TakesDeletions bool                `json:"takesDeletions,omitempty"`
	ToDelete       map[string]ToDelete `json:"toDelete,omitempty"`

	// NewFolders lists the locations the responder keeps in another folder than
	// when the two last synced (newfolder.go), "" being the main one. Only an
	// asker with no agreement of its own is told; any other is served nothing
	// of them. When it last synced says nothing about what is in them now.
	NewFolders []string `json:"newFolders,omitempty"`

	// SaveRecord is which save the responder is at and what it carries on from
	// (saverecord.go). Absent from a peer that predates it, or has no record.
	SaveRecord *SaveRecord `json:"saveRecord,omitempty"`

	// Shape is what the responder's main save location is on its disk:
	// ShapeFile or ShapeFolder, empty while nothing is there or from a build
	// that predates it. ExtraShapes is the same for its other locations, by
	// name. A single file and a folder holding other files must not sync
	// (shape.go).
	Shape       string            `json:"shape,omitempty"`
	ExtraShapes map[string]string `json:"extraShapes,omitempty"`

	// AutoSync is the game's "Sync automatically" switch on the responder,
	// after it has read the asker's (autosync.go). Absent from a build that
	// keeps that switch to itself.
	AutoSync *store.AutoSync `json:"autoSync,omitempty"`

	// SyncList is the game's list of files that shouldn't sync on the
	// responder (synclist.go). Absent from a build that keeps that to itself.
	SyncList *store.SyncList `json:"syncList,omitempty"`

	// Undecided lists the save locations the responder is asking its user
	// about, between its copy and the asker's (undecided.go), "" being the
	// main one. Absent, not empty, from a build that predates it.
	Undecided []string `json:"undecided"`

	// UndecidedCopies is the other device's copy each open question on the
	// responder is about, whichever device that is: save location ("" being
	// the main one) to the hash of its files. Without those asked only because
	// the asker asks them.
	UndecidedCopies map[string]string `json:"undecidedCopies,omitempty"`

	// asked is when this device asked for it, in Unix milliseconds.
	asked int64

	// unfiltered is Manifest as the peer sent it, once Manifest has been
	// through this device's exclusion rules.
	unfiltered delta.Manifest
}

// FileRef identifies one file inside one of a game's save locations.
//
// Root and RelPath are passed together rather than as adjacent string
// arguments on purpose: this is the code that decides where bytes land on
// disk, and two strings side by side in a parameter list is one transposition
// away from writing a config file into a save folder.
type FileRef struct {
	GameID string
	// Root is the save location's name; empty means the primary one.
	Root    string
	RelPath string
}

// ManifestQuery carries the game metadata that lets the remote side
// auto-track a game it doesn't know yet (same as the JS query params).
type ManifestQuery struct {
	Name     string
	SavePath string
	IsFile   bool
	// AppID and CoverURL let a peer that auto-tracks this game show the same
	// cover art, instead of a blank tile.
	AppID    string
	CoverURL string
	// Held identifies this device's files (heldstate.go heldKey), sent only when it
	// has no agreed state with the peer: has the peer held this save?
	Held string
	// NewFolders lists the locations this device has given another folder and
	// not yet settled with the peer (newfolder.go), "" being the main one. A
	// peer that has done the same with one of them answers for it all the same:
	// this device has no agreement left to misread it against.
	NewFolders []string
	// AutoSync is the game's "Sync automatically" switch on this device
	// (autosync.go).
	AutoSync *store.AutoSync
}

// BlockData is one fetched block.
type BlockData struct {
	Index int    `json:"index"`
	Data  []byte `json:"data"` // JSON-marshals to base64, matching the JS wire format
	// Length is always the block's real, uncompressed size — progress
	// accounting and the patch writer both depend on that.
	Length int `json:"length"`
	// Enc names the encoding applied to Data, empty meaning raw bytes. Only
	// ever set when the requester advertised support for it, so a peer that
	// predates this field never receives one. Transports decode before the
	// engine sees the block.
	Enc string `json:"enc,omitempty"`
}

// Transport moves sync protocol messages to a peer. The LAN implementation
// speaks HTTP to the peer's /api/p2p/* routes; the WAN implementation
// tunnels the same requests through the relay WebSocket.
type Transport interface {
	FetchManifest(ctx context.Context, peer Peer, gameID string, q ManifestQuery) (ManifestResponse, error)
	FetchBlocks(ctx context.Context, peer Peer, ref FileRef, blockIndices []int, blockSize int) ([]BlockData, error)
	DeleteRemote(ctx context.Context, peer Peer, ref FileRef) error
	TriggerPeerPull(peer Peer, gameID string)
	// ReportSyncEvent is fire-and-forget progress reporting to the peer.
	ReportSyncEvent(peer Peer, gameID, eventType string, data map[string]any)
}

// ProgressEvent feeds both the local dashboard and the remote peer's UI.
type ProgressEvent struct {
	PeerName         string  `json:"peerName"`
	Direction        string  `json:"direction,omitempty"`
	BytesTransferred int64   `json:"bytesTransferred,omitempty"`
	TotalBytes       int64   `json:"totalBytes,omitempty"`
	SpeedBytesPerSec float64 `json:"speedBytesPerSec,omitempty"`
	Percentage       int     `json:"percentage,omitempty"`
	Error            string  `json:"error,omitempty"`
	// Reason names an error trying again cannot fix, for the app to say what
	// can: ReasonShape, or "" for any other.
	Reason string `json:"reason,omitempty"`
}

// ReasonShape: the save is one file on one device and a folder of other files
// on the other (shape.go).
const ReasonShape = "shape"

// ProgressCallbacks are optional hooks into the dashboard WS hub.
type ProgressCallbacks struct {
	OnSyncStart    func(gameID string, ev ProgressEvent)
	OnSyncProgress func(gameID string, ev ProgressEvent)
	OnSyncComplete func(gameID string, ev ProgressEvent)
	OnSyncError    func(gameID string, ev ProgressEvent)
	OnConflict     func(gameID string)
	// OnSyncConfirmed fires when a game's sync state changed without a sync
	// running here: a peer reported that it finished, and this side verified
	// it. The dashboard shows a last-synced time per game, and this is the
	// one path that moves it with no OnSyncComplete to carry the news.
	OnSyncConfirmed func(gameID string)
}
