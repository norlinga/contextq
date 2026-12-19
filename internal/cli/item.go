package cli

import (
	"fmt"
	"io"
	"strings"

	"github.com/norlinga/contextq/internal/domain"
	"github.com/norlinga/contextq/internal/store"
	"github.com/spf13/cobra"
)

func newItemCommand(opts *options, stdout io.Writer) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "item",
		Short: "Manage queue items",
	}
	cmd.AddCommand(newItemPushCommand(opts, stdout))
	cmd.AddCommand(newItemPopCommand(opts, stdout))
	cmd.AddCommand(newItemListCommand(opts, stdout))
	cmd.AddCommand(newItemReadCommand(opts, stdout))
	cmd.AddCommand(newItemUpdateCommand(opts, stdout))
	cmd.AddCommand(newItemHistoryCommand(opts, stdout))
	return cmd
}

func newItemPushCommand(opts *options, stdout io.Writer) *cobra.Command {
	return &cobra.Command{
		Use:   "push <queue> <key>",
		Short: "Push an item key",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			st, err := openStore(opts)
			if err != nil {
				return err
			}
			item, err := st.PushItem(cmd.Context(), store.QueueRef(args[0]), args[1])
			if err != nil {
				return err
			}
			return writeItem(stdout, opts.jsonOutput, item)
		},
	}
}

func newItemPopCommand(opts *options, stdout io.Writer) *cobra.Command {
	var worker, requestID string
	cmd := &cobra.Command{
		Use:   "pop <queue>",
		Short: "Claim the next available item",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			st, err := openStore(opts)
			if err != nil {
				return err
			}
			item, err := st.PopAs(cmd.Context(), store.QueueRef(args[0]), worker, requestID)
			if err != nil {
				return err
			}
			return writeItem(stdout, opts.jsonOutput, item)
		},
	}
	cmd.Flags().StringVar(&worker, "worker", "", "worker label recorded on the claim")
	cmd.Flags().StringVar(&requestID, "request-id", "", "unique pop request ID to reuse only when retrying this claim")
	return cmd
}

func newItemListCommand(opts *options, stdout io.Writer) *cobra.Command {
	var stateText string
	var key string
	var limit int
	cmd := &cobra.Command{
		Use:   "list <queue>",
		Short: "List queue items",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			state, err := parseOptionalState(stateText)
			if err != nil {
				return err
			}
			st, err := openStore(opts)
			if err != nil {
				return err
			}
			items, err := st.ListItems(cmd.Context(), store.QueueRef(args[0]), store.ListItemsFilter{State: state, Key: key, Limit: limit})
			if err != nil {
				return err
			}
			if opts.jsonOutput {
				return writeJSON(stdout, items)
			}
			for _, item := range items {
				if _, err := fmt.Fprintf(stdout, "%s\t%s\t%s\t%s\n", item.ID, item.State, item.Key, item.UpdatedAt.Format("2006-01-02T15:04:05Z07:00")); err != nil {
					return err
				}
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&stateText, "state", "", "filter by item state")
	cmd.Flags().StringVar(&key, "key", "", "filter by key")
	cmd.Flags().IntVar(&limit, "limit", 0, "maximum items to return")
	return cmd
}

func newItemReadCommand(opts *options, stdout io.Writer) *cobra.Command {
	return &cobra.Command{
		Use:   "read <queue> <key>",
		Short: "Read the latest lifecycle for a key",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			st, err := openStore(opts)
			if err != nil {
				return err
			}
			details, err := st.GetItem(cmd.Context(), store.QueueRef(args[0]), args[1])
			if err != nil {
				return err
			}
			if opts.jsonOutput {
				return writeJSON(stdout, details)
			}
			return writeItem(stdout, false, details.Current)
		},
	}
}

func newItemUpdateCommand(opts *options, stdout io.Writer) *cobra.Command {
	var itemID, note string
	cmd := &cobra.Command{
		Use:   "update <queue> <key> <state>",
		Short: "Update the active lifecycle state for a key",
		Args:  cobra.ExactArgs(3),
		RunE: func(cmd *cobra.Command, args []string) error {
			state, err := parseState(args[2])
			if err != nil {
				return err
			}
			st, err := openStore(opts)
			if err != nil {
				return err
			}
			var item domain.Item
			if cmd.Flags().Changed("item-id") {
				item, err = st.UpdateByID(cmd.Context(), store.QueueRef(args[0]), args[1], itemID, state, note)
			} else {
				if note != "" {
					return fmt.Errorf("--note requires --item-id")
				}
				item, err = st.UpdateItemState(cmd.Context(), store.QueueRef(args[0]), args[1], state)
			}
			if err != nil {
				return err
			}
			return writeItem(stdout, opts.jsonOutput, item)
		},
	}
	cmd.Flags().StringVar(&itemID, "item-id", "", "target only this lifecycle ID")
	cmd.Flags().StringVar(&note, "note", "", "outcome note (requires --item-id)")
	return cmd
}

func newItemHistoryCommand(opts *options, stdout io.Writer) *cobra.Command {
	return &cobra.Command{
		Use:   "history <queue> <key>",
		Short: "Read all lifecycle events for a key",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			st, err := openStore(opts)
			if err != nil {
				return err
			}
			events, err := st.GetItemHistory(cmd.Context(), store.QueueRef(args[0]), args[1])
			if err != nil {
				return err
			}
			if opts.jsonOutput {
				return writeJSON(stdout, events)
			}
			for _, event := range events {
				if _, err := fmt.Fprintf(stdout, "%s\t%s\t%s\t%s\n", event.ID, event.Type, event.State, event.CreatedAt.Format("2006-01-02T15:04:05Z07:00")); err != nil {
					return err
				}
			}
			return nil
		},
	}
}

func parseOptionalState(text string) (domain.ItemState, error) {
	if text == "" {
		return "", nil
	}
	return parseState(text)
}

func parseState(text string) (domain.ItemState, error) {
	state := domain.ItemState(strings.ToUpper(text))
	if !state.Valid() {
		return "", fmt.Errorf("invalid item state %q", text)
	}
	return state, nil
}
