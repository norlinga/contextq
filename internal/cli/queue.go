package cli

import (
	"fmt"
	"io"

	"github.com/norlinga/contextq/internal/store"
	"github.com/spf13/cobra"
)

func newQueueCommand(opts *options, stdout io.Writer) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "queue",
		Short: "Manage queues",
	}
	cmd.AddCommand(newQueueCreateCommand(opts, stdout))
	cmd.AddCommand(newQueueListCommand(opts, stdout))
	cmd.AddCommand(newQueueReadCommand(opts, stdout))
	cmd.AddCommand(newQueueDestroyCommand(opts, stdout))
	return cmd
}

func newQueueCreateCommand(opts *options, stdout io.Writer) *cobra.Command {
	var name string
	cmd := &cobra.Command{
		Use:   "create <context>",
		Short: "Create a queue",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			st, err := openStore(opts)
			if err != nil {
				return err
			}
			q, err := st.CreateQueue(cmd.Context(), store.CreateQueueInput{Name: name, Context: args[0]})
			if err != nil {
				return err
			}
			if opts.jsonOutput {
				return writeJSON(stdout, q)
			}
			_, err = fmt.Fprintln(stdout, q.ID)
			return err
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "optional queue name")
	return cmd
}

func newQueueListCommand(opts *options, stdout io.Writer) *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List queues",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			st, err := openStore(opts)
			if err != nil {
				return err
			}
			queues, err := st.ListQueues(cmd.Context(), store.ListQueuesFilter{})
			if err != nil {
				return err
			}
			if opts.jsonOutput {
				return writeJSON(stdout, queues)
			}
			for _, q := range queues {
				name := q.Name
				if name == "" {
					name = "-"
				}
				if _, err := fmt.Fprintf(stdout, "%s\t%s\t%s\n", q.ID, name, q.UpdatedAt.Format("2006-01-02T15:04:05Z07:00")); err != nil {
					return err
				}
			}
			return nil
		},
	}
}

func newQueueReadCommand(opts *options, stdout io.Writer) *cobra.Command {
	return &cobra.Command{
		Use:   "read <queue>",
		Short: "Read queue details",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			st, err := openStore(opts)
			if err != nil {
				return err
			}
			q, err := st.GetQueue(cmd.Context(), store.QueueRef{Value: args[0]})
			if err != nil {
				return err
			}
			if opts.jsonOutput {
				return writeJSON(stdout, q)
			}
			_, err = fmt.Fprintf(stdout, "id: %s\nname: %s\ncontext: %s\ncreated_at: %s\nupdated_at: %s\ntotal_items: %d\navailable: %d\nclaimed: %d\ndone: %d\nfailed: %d\ncanceled: %d\n",
				q.ID,
				q.Name,
				q.Context,
				q.CreatedAt.Format("2006-01-02T15:04:05Z07:00"),
				q.UpdatedAt.Format("2006-01-02T15:04:05Z07:00"),
				q.Summary.TotalItems,
				q.Summary.Available,
				q.Summary.Claimed,
				q.Summary.Done,
				q.Summary.Failed,
				q.Summary.Canceled)
			return err
		},
	}
}

func newQueueDestroyCommand(opts *options, stdout io.Writer) *cobra.Command {
	var force bool
	cmd := &cobra.Command{
		Use:   "destroy <queue>",
		Short: "Destroy a queue",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !force {
				return store.ErrForceRequired
			}
			st, err := openStore(opts)
			if err != nil {
				return err
			}
			if err := st.DestroyQueue(cmd.Context(), store.QueueRef{Value: args[0]}); err != nil {
				return err
			}
			if opts.jsonOutput {
				return writeJSON(stdout, map[string]bool{"destroyed": true})
			}
			_, err = fmt.Fprintln(stdout, "destroyed")
			return err
		},
	}
	cmd.Flags().BoolVarP(&force, "force", "f", false, "destroy without prompting")
	return cmd
}
