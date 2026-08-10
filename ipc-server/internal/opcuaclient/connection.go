package opcuaclient

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/awcullen/opcua/client"
	"github.com/awcullen/opcua/ua"

	"github.com/abheek/goPLC/ipc-server/internal/ipccore"
	"github.com/abheek/goPLC/ipc-server/internal/logx"
	"github.com/abheek/goPLC/shared/mailbox"
)

const (
	handleStrobe = 1001
	handleSeq    = 1002

	maxBackoff = 30 * time.Second
)

// connection is one PLC's OPC UA client session: its own publish loop, its own
// worker, and its own heartbeat. M1 and M2 connections never share a request
// queue (per-connection goroutines invariant).
type connection struct {
	mgr      *Manager
	plcID    string
	endpoint string
	nsURI    string
	pollRate time.Duration
	core     *ipccore.Core

	writeMu sync.Mutex
	ch      *client.Client
	nodes   map[string]ua.NodeID

	lastStrobe bool
	lastSeq    uint32
	hbCounter  uint32

	strobes chan struct{}
}

func newConnection(m *Manager, plcID, endpoint, nsURI string, pollRate time.Duration) *connection {
	return &connection{
		mgr:      m,
		plcID:    plcID,
		endpoint: endpoint,
		nsURI:    nsURI,
		pollRate: pollRate,
		core:     m.core,
		strobes:  make(chan struct{}, 1),
	}
}

// run drives the connection through connect/serve/reconnect cycles until the
// parent context is cancelled.
func (c *connection) run(ctx context.Context) {
	backoff := time.Second
	for {
		if ctx.Err() != nil {
			return
		}
		err := c.serve(ctx)
		if ctx.Err() != nil {
			return
		}
		if err == nil {
			err = errors.New("connection closed")
		}
		logx.Warnf("opcuaclient %s: disconnected from %s: %v (retry in %s)", c.plcID, c.endpoint, err, backoff)
		select {
		case <-time.After(backoff):
		case <-ctx.Done():
			return
		}
		if backoff < maxBackoff {
			backoff *= 2
		}
	}
}

// serve connects, subscribes, and serves requests until the connection fails.
func (c *connection) serve(parent context.Context) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()

	ch, err := client.Dial(ctx, c.endpoint,
		client.WithApplicationName("goplc-ipc"),
		client.WithSessionName("goplc-ipc-"+c.plcID),
		client.WithConnectTimeout(5000),
		client.WithInsecureSkipVerify(),
	)
	if err != nil {
		return fmt.Errorf("dial %s: %w", c.endpoint, err)
	}
	defer func() {
		_ = ch.Abort(context.Background())
	}()

	c.setClient(ch)
	defer c.setClient(nil)

	nsIndex, err := c.discoverNamespace(ctx, ch)
	if err != nil {
		return err
	}
	c.nodes = make(map[string]ua.NodeID, len(mailbox.TagsByName))
	for name := range mailbox.TagsByName {
		c.nodes[name] = ua.NewNodeIDString(nsIndex, name)
	}

	subID, err := c.createSubscription(ctx, ch)
	if err != nil {
		return err
	}
	if err := c.createMonitoredItems(ctx, ch, subID); err != nil {
		return err
	}
	if err := c.initEdges(ctx, ch); err != nil {
		return err
	}

	defer c.markIPCDisconnected()
	if err := c.setIPCConnected(ctx, true); err != nil {
		// Keep the mailbox usable while older PLC programs are being upgraded
		// to expose St_IPCConnected. The heartbeat remains the fallback signal.
		logx.Warnf("opcuaclient %s: could not publish connected status: %v", c.plcID, err)
	}

	go c.heartbeat(ctx)
	go c.worker(ctx)

	logx.Infof("opcuaclient %s: connected to %s (ns=%d)", c.plcID, c.endpoint, nsIndex)
	if err := c.publishLoop(ctx, ch, subID); err != nil && ctx.Err() == nil {
		return fmt.Errorf("publish loop: %w", err)
	}
	return nil
}

func (c *connection) setIPCConnected(ctx context.Context, connected bool) error {
	return c.write(ctx, map[string]interface{}{mailbox.StIPCConnected: connected})
}

func (c *connection) markIPCDisconnected() {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := c.setIPCConnected(ctx, false); err != nil {
		logx.Warnf("opcuaclient %s: could not publish disconnected status: %v", c.plcID, err)
	}
}

func (c *connection) setClient(ch *client.Client) {
	c.writeMu.Lock()
	c.ch = ch
	c.writeMu.Unlock()
}

func (c *connection) client() *client.Client {
	c.writeMu.Lock()
	ch := c.ch
	c.writeMu.Unlock()
	return ch
}

// discoverNamespace finds the namespace index hosting the mailbox tags by
// matching the configured namespace URI against the server's namespace array.
func (c *connection) discoverNamespace(ctx context.Context, ch *client.Client) (uint16, error) {
	resp, err := ch.Read(ctx, &ua.ReadRequest{NodesToRead: []ua.ReadValueID{
		{NodeID: ua.VariableIDServerNamespaceArray, AttributeID: ua.AttributeIDValue},
	}})
	if err != nil {
		return 0, err
	}
	if len(resp.Results) == 0 || !resp.Results[0].StatusCode.IsGood() {
		return 0, errors.New("namespace array unavailable")
	}
	arr, ok := resp.Results[0].Value.([]string)
	if !ok {
		return 0, errors.New("unexpected namespace array type")
	}
	for i, uri := range arr {
		if uri == c.nsURI {
			return uint16(i), nil
		}
	}
	return 0, fmt.Errorf("namespace %q not found on %s", c.nsURI, c.endpoint)
}

func (c *connection) createSubscription(ctx context.Context, ch *client.Client) (uint32, error) {
	interval := float64(c.pollRate.Milliseconds())
	if interval < 50 {
		interval = 50
	}
	resp, err := ch.CreateSubscription(ctx, &ua.CreateSubscriptionRequest{
		RequestedPublishingInterval: interval,
		RequestedMaxKeepAliveCount:  30,
		RequestedLifetimeCount:      30 * 3,
		PublishingEnabled:           true,
	})
	if err != nil {
		return 0, err
	}
	return resp.SubscriptionID, nil
}

func (c *connection) createMonitoredItems(ctx context.Context, ch *client.Client, subID uint32) error {
	_, err := ch.CreateMonitoredItems(ctx, &ua.CreateMonitoredItemsRequest{
		SubscriptionID:     subID,
		TimestampsToReturn: ua.TimestampsToReturnBoth,
		ItemsToCreate: []ua.MonitoredItemCreateRequest{
			{
				ItemToMonitor:  ua.ReadValueID{NodeID: c.nodes[mailbox.ReqStrobe], AttributeID: ua.AttributeIDValue},
				MonitoringMode: ua.MonitoringModeReporting,
				RequestedParameters: ua.MonitoringParameters{
					ClientHandle:     handleStrobe,
					QueueSize:        1,
					DiscardOldest:    true,
					SamplingInterval: 100.0,
				},
			},
			{
				ItemToMonitor:  ua.ReadValueID{NodeID: c.nodes[mailbox.ReqSeq], AttributeID: ua.AttributeIDValue},
				MonitoringMode: ua.MonitoringModeReporting,
				RequestedParameters: ua.MonitoringParameters{
					ClientHandle:     handleSeq,
					QueueSize:        1,
					DiscardOldest:    true,
					SamplingInterval: 100.0,
				},
			},
		},
	})
	return err
}

// initEdges seeds the rising-edge state from the current values so a strobe
// left high from a previous session does not re-execute.
func (c *connection) initEdges(ctx context.Context, ch *client.Client) error {
	resp, err := ch.Read(ctx, &ua.ReadRequest{NodesToRead: []ua.ReadValueID{
		{NodeID: c.nodes[mailbox.ReqStrobe], AttributeID: ua.AttributeIDValue},
		{NodeID: c.nodes[mailbox.ReqSeq], AttributeID: ua.AttributeIDValue},
	}})
	if err != nil {
		return err
	}
	if len(resp.Results) >= 2 {
		c.lastStrobe = asBool(resp.Results[0].Value)
		c.lastSeq = asUint32(resp.Results[1].Value)
	}
	return nil
}

// publishLoop receives data-change notifications and fires a strobe event on a
// rising edge of Req_Strobe. It never executes commands itself.
func (c *connection) publishLoop(ctx context.Context, ch *client.Client, subID uint32) error {
	req := &ua.PublishRequest{
		RequestHeader:                ua.RequestHeader{TimeoutHint: 60000},
		SubscriptionAcknowledgements: []ua.SubscriptionAcknowledgement{},
	}
	for {
		resp, err := ch.Publish(ctx, req)
		if err != nil {
			return err
		}
		for _, nd := range resp.NotificationMessage.NotificationData {
			dcn, ok := nd.(ua.DataChangeNotification)
			if !ok {
				continue
			}
			for _, item := range dcn.MonitoredItems {
				switch item.ClientHandle {
				case handleStrobe:
					strobe := asBool(item.Value.Value)
					if strobe && !c.lastStrobe {
						select {
						case c.strobes <- struct{}{}:
						default:
							logx.Warnf("opcuaclient %s: request strobe while one is in flight", c.plcID)
						}
					}
					c.lastStrobe = strobe
				case handleSeq:
					c.lastSeq = asUint32(item.Value.Value)
				}
			}
		}
		req = &ua.PublishRequest{
			RequestHeader: ua.RequestHeader{TimeoutHint: 60000},
			SubscriptionAcknowledgements: []ua.SubscriptionAcknowledgement{
				{SequenceNumber: resp.NotificationMessage.SequenceNumber, SubscriptionID: resp.SubscriptionID},
			},
		}
	}
}

// worker executes exactly one command per strobe event, off the publish loop.
func (c *connection) worker(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-c.strobes:
			if err := c.execute(ctx); err != nil && ctx.Err() == nil {
				logx.Errorf("opcuaclient %s: execute: %v", c.plcID, err)
			}
		}
	}
}

// heartbeat writes an incrementing St_HB once per second so the PLC can detect
// whether the IPC client is alive.
func (c *connection) heartbeat(ctx context.Context) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			c.hbCounter++
			if err := c.write(ctx, map[string]interface{}{mailbox.StHB: c.hbCounter}); err != nil && ctx.Err() == nil {
				logx.Warnf("opcuaclient %s: heartbeat write: %v", c.plcID, err)
			}
		}
	}
}

// execute reads the request mailbox snapshot, dispatches it against the shared
// core, writes the response, and performs the M1→M2 batch handoff when needed.
func (c *connection) execute(ctx context.Context) error {
	vals, err := c.readReqTags(ctx)
	if err != nil {
		return err
	}
	code := asUint16(vals[mailbox.ReqCode])
	seq := asUint32(vals[mailbox.ReqSeq])
	req := c.buildRequest(code, vals)
	res := c.dispatch(req, code)
	if err := c.writeResponse(ctx, seq, res); err != nil {
		return err
	}
	logx.Infof("opcuaclient %s: code=%d seq=%d success=%v msg=%s", c.plcID, code, seq, res.Success, res.Message)
	if code == mailbox.OpPreparePrint && res.Success && c.plcID == mailbox.PlcM1ID {
		c.mgr.handoffToM2()
	}
	return nil
}

// readReqTags snapshots all request tags in a single read.
func (c *connection) readReqTags(ctx context.Context) (map[string]interface{}, error) {
	ch := c.client()
	if ch == nil {
		return nil, errors.New("not connected")
	}
	nodes := make([]ua.ReadValueID, 0, len(mailbox.RequestTags))
	for _, name := range mailbox.RequestTags {
		nodes = append(nodes, ua.ReadValueID{NodeID: c.nodes[name], AttributeID: ua.AttributeIDValue})
	}
	resp, err := ch.Read(ctx, &ua.ReadRequest{NodesToRead: nodes})
	if err != nil {
		return nil, err
	}
	vals := make(map[string]interface{}, len(resp.Results))
	for i, name := range mailbox.RequestTags {
		if i >= len(resp.Results) {
			break
		}
		r := resp.Results[i]
		if !r.StatusCode.IsGood() {
			continue
		}
		vals[name] = r.Value
	}
	return vals, nil
}

// write publishes a set of tag values in one WriteRequest, coercing each value
// to its declared type and truncating strings to the tag's width.
func (c *connection) write(ctx context.Context, values map[string]interface{}) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if c.ch == nil {
		return errors.New("not connected")
	}
	writes := make([]ua.WriteValue, 0, len(values))
	names := make([]string, 0, len(values))
	for name, v := range values {
		if _, ok := mailbox.TagsByName[name]; !ok {
			continue
		}
		writes = append(writes, ua.WriteValue{
			NodeID:      c.nodes[name],
			AttributeID: ua.AttributeIDValue,
			Value:       ua.NewDataValue(coerce(name, v), ua.Good, time.Now(), 0, time.Now(), 0),
		})
		names = append(names, name)
	}
	if len(writes) == 0 {
		return nil
	}
	resp, err := c.ch.Write(ctx, &ua.WriteRequest{NodesToWrite: writes})
	if err != nil {
		return err
	}
	for i, status := range resp.Results {
		if !status.IsGood() {
			logx.Warnf("opcuaclient %s: write %s failed: 0x%08X", c.plcID, names[i], uint32(status))
		}
	}
	return nil
}
