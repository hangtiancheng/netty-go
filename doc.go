// Package netty builds client and server connections around per-channel
// handler pipelines. NewBootstrap uses TCP and a bounded asynchronous write
// queue by default. Configure connection handlers with WithChildInitializer
// and WithClientInitializer before listening or dialing.
//
// Inbound handlers run from the head of the pipeline to its tail. Outbound
// handlers run in reverse order. A handler forwards a message explicitly.
// HandlerContext.Write starts before the current handler, while Channel.Write
// traverses the entire outbound pipeline.
//
// A channel serializes reads. Concurrent writes, events and inactive
// notifications may overlap with reads. Protect shared handler state and
// allocate stateful codecs separately for each connection.
package netty
