// Copyright (c) Liam Stanley <me@liamstanley.io>. All rights reserved. Use
// of this source code is governed by the MIT license that can be found in
// the LICENSE file.

package girc

import (
	"reflect"
	"testing"
	"time"
)

func debounce(delay time.Duration, done chan bool, f func()) {
	var init bool
	for {
		select {
		case <-done:
			init = true
		case <-time.After(delay):
			if init {
				f()
				return
			}
		}
	}
}

// The second RPL_ISUPPORT reply uses soju's trailing text. Servers word it
// freely, so its tokens must be honored regardless.
const mockConnStartState = `:dummy.int NOTICE * :*** Looking up your hostname...
:dummy.int NOTICE * :*** Checking Ident
:dummy.int NOTICE * :*** Found your hostname
:dummy.int NOTICE * :*** No Ident response
:dummy.int 001 nick :Welcome to the DUMMY Internet Relay Chat Network nick
:dummy.int 005 nick NETWORK=DummyIRC NICKLEN=20 :are supported by this server
:dummy.int 005 nick PREFIX=(qYaohv)~!&@%+ :are supported
:dummy.int 375 nick :- dummy.int Message of the Day -
:dummy.int 372 nick :example motd
:dummy.int 376 nick :End of /MOTD command.
:nick!~user@local.int JOIN #channel * :realname
:dummy.int 332 nick #channel :example topic
:dummy.int 353 nick = #channel :nick!~user@local.int @nick2!nick2@other.int ~founder!founder@other.int !&k4li!k4li@other.int
:dummy.int 366 nick #channel :End of /NAMES list.
:dummy.int 354 nick 1 #channel ~user local.int nick 0 :realname
:dummy.int 354 nick 1 #channel nick2 other.int nick2 nick2 :realname2
:dummy.int 315 nick #channel :End of /WHO list.
:nick!~user@local.int JOIN #channel2 * :realname
:dummy.int 332 nick #channel2 :example init topic
:dummy.int 353 nick = #channel2 :nick!~user@local.int @nick2!nick2@other.int
:dummy.int 366 nick #channel2 :End of /NAMES list.
:dummy.int 354 nick 1 #channel2 ~user local.int nick 0 :realname
:dummy.int 354 nick 1 #channel2 nick2 other.int nick2 nick2 :realname2
:dummy.int 315 nick #channel2 :End of /WHO list.
:dummy.int TOPIC #channel2 :example topic
`

const mockConnEndState = `:nick2!nick2@other.int QUIT :example reason
:founder!founder@other.int QUIT :example reason
:k4li!k4li@other.int QUIT :example reason
:nick!~user@local.int PART #channel2 :example reason
:nick!~user@local.int NICK newnick
`

func TestState(t *testing.T) {
	c, conn, server := genMockConn()
	defer c.Close()
	go mockReadBuffer(conn)

	go func() {
		err := c.MockConnect(server)
		if err != nil {
			panic(err)
		}
	}()

	bounceStart := make(chan bool, 1)
	finishStart := make(chan bool, 1)
	go debounce(250*time.Millisecond, bounceStart, func() {
		if motd := c.ServerMOTD(); motd != "example motd" {
			t.Fatalf("Client.ServerMOTD() returned invalid MOTD: %q", motd)
		}

		if network := c.NetworkName(); network != "DummyIRC" {
			t.Fatalf("Client.NetworkName() returned invalid network name: %q", network)
		}

		if caseExample, ok := c.GetServerOption("NICKLEN"); !ok || caseExample != "20" {
			t.Fatalf("Client.GetServerOptions returned invalid ISUPPORT variable")
		}

		users := c.UserList()
		channels := c.ChannelList()

		if !reflect.DeepEqual(users, []string{"founder", "k4li", "nick", "nick2"}) {
			// This could fail too, if sorting isn't occurring.
			t.Fatalf("got state users %#v, wanted: %#v", users, []string{"founder", "k4li", "nick", "nick2"})
		}

		if !reflect.DeepEqual(channels, []string{"#channel", "#channel2"}) {
			// This could fail too, if sorting isn't occurring.
			t.Fatalf("got state channels %#v, wanted: %#v", channels, []string{"#channel", "#channel2"})
		}

		fullChannels := c.Channels()
		for i := 0; i < len(fullChannels); i++ {
			if fullChannels[i].Name != channels[i] {
				t.Fatalf("fullChannels name doesn't map to same name in ChannelsList: %q :: %#v", fullChannels[i].Name, channels)
			}
		}

		fullUsers := c.Users()
		for i := 0; i < len(fullUsers); i++ {
			if fullUsers[i].Nick != users[i] {
				t.Fatalf("fullUsers nick doesn't map to same nick in UsersList: %q :: %#v", fullUsers[i].Nick, users)
			}
		}

		ch := c.LookupChannel("#channel")
		if ch == nil {
			t.Fatal("Client.LookupChannel returned nil on existing channel")
		}

		adm := ch.Admins(c)
		admList := []string{}
		for i := 0; i < len(adm); i++ {
			admList = append(admList, adm[i].Nick)
		}
		trusted := ch.Trusted(c)
		trustedList := []string{}
		for i := 0; i < len(trusted); i++ {
			trustedList = append(trustedList, trusted[i].Nick)
		}

		if !reflect.DeepEqual(admList, []string{"founder", "k4li", "nick2"}) {
			t.Fatalf("got Channel.Admins() == %#v, wanted %#v", admList, []string{"founder", "k4li", "nick2"})
		}

		if !reflect.DeepEqual(trustedList, []string{"founder", "k4li", "nick2"}) {
			t.Fatalf("got Channel.Trusted() == %#v, wanted %#v", trustedList, []string{"founder", "k4li", "nick2"})
		}

		if topic := ch.Topic; topic != "example topic" {
			t.Fatalf("Channel.Topic == %q, want \"example topic\"", topic)
		}

		if in := ch.UserIn("nick"); !in {
			t.Fatalf("Channel.UserIn == %t, want %t", in, true)
		}

		if in := ch.UserIn("founder"); !in {
			t.Fatalf("Channel.UserIn == %t for advertised prefix, want %t", in, true)
		}
		if in := ch.UserIn("k4li"); !in {
			t.Fatalf("Channel.UserIn == %t for advertised prefix, want %t", in, true)
		}

		if users := ch.Users(c); len(users) != 4 {
			t.Fatalf("Channel.Users == %#v, wanted length of 4", users)
		}

		founder := c.LookupUser("founder")
		founderPerms, ok := founder.Perms.Lookup("#channel")
		if !ok || !founderPerms.Owner || founderPerms.Prefixes != "~" {
			t.Fatalf("founder permissions = %#v, want owner prefix ~", founderPerms)
		}

		k4li := c.LookupUser("k4li")
		k4liPerms, ok := k4li.Perms.Lookup("#channel")
		if !ok || !k4liPerms.Admin || k4liPerms.Prefixes != "!&" {
			t.Fatalf("k4li permissions = %#v, want advertised prefixes !& and admin", k4liPerms)
		}

		if h := c.GetHost(); h != "local.int" {
			t.Fatalf("Client.GetHost() == %q, want local.int", h)
		}

		if nick := c.GetNick(); nick != "nick" {
			t.Fatalf("Client.GetNick() == %q, want nick", nick)
		}

		if ident := c.GetIdent(); ident != "~user" {
			t.Fatalf("Client.GetIdent() == %q, want ~user", ident)
		}

		user := c.LookupUser("nick")
		if user == nil {
			t.Fatal("Client.LookupUser() returned nil on existing user")
		}

		if !reflect.DeepEqual(user.ChannelList, []string{"#channel", "#channel2"}) {
			t.Fatalf("User.ChannelList == %#v, wanted %#v", user.ChannelList, []string{"#channel", "#channel2"})
		}

		if count := len(user.Channels(c)); count != 2 {
			t.Fatalf("len(User.Channels) == %d, want 2", count)
		}

		if user.Nick != "nick" {
			t.Fatalf("User.Nick == %q, wanted \"nick\"", user.Nick)
		}

		if user.Extras.Name != "realname" {
			t.Fatalf("User.Extras.Name == %q, wanted \"realname\"", user.Extras.Name)
		}

		if user.Host != "local.int" {
			t.Fatalf("User.Host == %q, wanted \"local.int\"", user.Host)
		}

		if user.Ident != "~user" {
			t.Fatalf("User.Ident == %q, wanted \"~user\"", user.Ident)
		}

		if !user.InChannel("#channel2") {
			t.Fatal("User.InChannel() returned false for existing channel")
		}

		if ch2 := c.LookupChannel("#channel2"); ch2.Topic != "example topic" {
			t.Fatalf("Channel.Topic == %q, want \"example topic\"", ch2.Topic)
		}

		finishStart <- true
	})

	cuid := c.Handlers.AddBg(UPDATE_STATE, func(_ *Client, _ Event) {
		bounceStart <- true
	})

	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	_, err := conn.Write([]byte(mockConnStartState))
	if err != nil {
		panic(err)
	}

	select {
	case <-finishStart:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out while waiting for state update start")
	}
	c.Handlers.Remove(cuid)

	bounceEnd := make(chan bool, 1)
	finishEnd := make(chan bool, 1)
	go debounce(250*time.Millisecond, bounceEnd, func() {
		if !reflect.DeepEqual(c.ChannelList(), []string{"#channel"}) {
			t.Fatalf("Client.ChannelList() == %#v, wanted %#v", c.ChannelList(), []string{"#channel"})
		}

		if !reflect.DeepEqual(c.UserList(), []string{"newnick"}) {
			t.Fatalf("Client.UserList() == %#v, wanted %#v", c.UserList(), []string{"newnick"})
		}

		user := c.LookupUser("newnick")
		if user == nil {
			t.Fatal("Client.LookupUser() returned nil for existing user")
		}

		if !reflect.DeepEqual(user.ChannelList, []string{"#channel"}) {
			t.Fatalf("user.ChannelList == %q, wanted %q", user.ChannelList, []string{"#channel"})
		}

		channel := c.LookupChannel("#channel")
		if channel == nil {
			t.Fatal("Client.LookupChannel() returned nil for existing channel")
		}

		if !reflect.DeepEqual(channel.UserList, []string{"newnick"}) {
			t.Fatalf("channel.UserList == %q, wanted %q", channel.UserList, []string{"newnick"})
		}

		finishEnd <- true
	})

	cuid = c.Handlers.AddBg(UPDATE_STATE, func(_ *Client, _ Event) {
		bounceEnd <- true
	})

	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	_, err = conn.Write([]byte(mockConnEndState))
	if err != nil {
		panic(err)
	}

	select {
	case <-finishEnd:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out while waiting for state update end")
	}
	c.Handlers.Remove(cuid)
}

// Channel and nick names are normalized more than once while updating state, so
// ToRFC1459 has to be idempotent for non-ASCII names. When it wasn't, parting a
// channel left its users in state, and their later QUIT caused a panic.
func TestStateNonASCIIChannelPartThenQuit(t *testing.T) {
	c := New(Config{Server: "dummy.int", Nick: "nick", User: "user"})

	handleJOIN(c, *ParseEvent(":nick!~user@local.int JOIN #café"))
	handleJOIN(c, *ParseEvent(":nick2!nick2@other.int JOIN #café"))

	if users := c.UserList(); !reflect.DeepEqual(users, []string{"nick", "nick2"}) {
		t.Fatalf("Client.UserList() after JOIN == %#v, wanted %#v", users, []string{"nick", "nick2"})
	}

	handlePART(c, *ParseEvent(":nick!~user@local.int PART #café"))

	if users := c.UserList(); len(users) != 0 {
		t.Errorf("Client.UserList() after PART == %#v, wanted no users", users)
	}

	handleQUIT(c, *ParseEvent(":nick2!nick2@other.int QUIT :example reason"))
}

func TestPermsPrefixes(t *testing.T) {
	const prefixModes = "qYaohv"
	const prefixes = "~!&@%+"

	channelModes := NewCModesWithPrefixModes(ModeDefaults, prefixModes, prefixes)
	parsed := channelModes.Parse("+Y", []string{"k4li"})
	if len(parsed) != 1 || parsed[0].setting || parsed[0].args != "k4li" {
		t.Fatalf("parsed custom membership mode = %#v, want temporary mode for k4li", parsed)
	}

	var perms Perms
	perms.setPrefixes("!&", prefixModes, prefixes)
	if !perms.Admin || perms.Prefixes != "!&" {
		t.Fatalf("permissions after NAMES = %#v, want advertised prefixes !& and admin", perms)
	}

	perms.setFromMode(CMode{name: 'Y', add: false}, prefixModes, prefixes)
	if !perms.Admin || perms.Prefixes != "&" {
		t.Fatalf("permissions after removing custom mode = %#v, want prefix & and admin", perms)
	}

	perms.setFromMode(CMode{name: 'q', add: true}, prefixModes, prefixes)
	if !perms.Owner || !perms.Admin || perms.Prefixes != "~&" {
		t.Fatalf("permissions after adding owner mode = %#v, want prefixes ~& and owner/admin", perms)
	}
}
