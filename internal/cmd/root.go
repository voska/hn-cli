package cmd

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/voska/hn-cli/internal/api"
	"github.com/voska/hn-cli/internal/output"
)

var (
	appVersion = "dev"
	appCommit  = ""
	appDate    = ""

	jsonOutput bool
	hnClient   *api.Client
)

// ErrNoResults signals an empty result set (exit code 3).
type ErrNoResults struct{}

func (e ErrNoResults) Error() string { return "no results" }

func SetVersion(v, c, d string) {
	appVersion = v
	appCommit = c
	appDate = d
	rootCmd.Version = v
}

var rootCmd = &cobra.Command{
	Use:           "hn",
	Short:         "Hacker News CLI - search, read, and browse HN",
	Long:          "Agent-friendly CLI for Hacker News via the Algolia API.",
	SilenceUsage:  true,
	SilenceErrors: true,
}

func init() {
	rootCmd.PersistentFlags().BoolVar(&jsonOutput, "json", false, "JSON output")

	rootCmd.AddCommand(searchCmd, overCmd)
	rootCmd.AddCommand(frontCmd)
	rootCmd.AddCommand(readCmd)
	rootCmd.AddCommand(userCmd)
	rootCmd.AddCommand(statusCmd)
	rootCmd.AddCommand(versionCmd)
}

// Execute runs the root command and returns any error.
func Execute() error {
	return rootCmd.Execute()
}

// ExitCode maps sentinel errors to process exit codes.
func ExitCode(err error) int {
	switch {
	case errors.As(err, &ErrNoResults{}):
		return 3
	case errors.Is(err, api.ErrNotFound):
		return 5
	case errors.Is(err, api.ErrRetryable):
		return 8
	default:
		return 1
	}
}

func client() *api.Client {
	if hnClient == nil {
		hnClient = api.DefaultClient()
	}
	return hnClient
}

// --- search ---

type searchFilters struct {
	num, page         int
	after, before     string
	tag, by           string
	comments, urlOnly bool
}

func (f *searchFilters) bind(cmd *cobra.Command) {
	flags := cmd.Flags()
	flags.IntVarP(&f.num, "num", "n", 20, "Number of results")
	flags.IntVar(&f.page, "page", 0, "Result page, starting at 0")
	flags.StringVar(&f.after, "after", "", "Only results after date (YYYY-MM-DD)")
	flags.StringVar(&f.before, "before", "", "Only results before date (YYYY-MM-DD)")
	flags.StringVar(&f.tag, "tag", "", "Only this Algolia tag: show_hn, ask_hn, front_page")
	flags.StringVar(&f.by, "by", "", "Only this author")
}

// parseDate reads a YYYY-MM-DD flag value, or returns nil when it is unset.
func parseDate(value string) (*time.Time, error) {
	if value == "" {
		return nil, nil
	}
	t, err := time.Parse("2006-01-02", value)
	if err != nil {
		return nil, fmt.Errorf("invalid date %q (use YYYY-MM-DD)", value)
	}
	return &t, nil
}

var (
	search, over searchFilters
	searchSort   string
	searchMinPts int
	errPoints    = errors.New("points must be a positive integer")
)

var searchCmd = &cobra.Command{
	Use:     "search [QUERY]",
	Aliases: []string{"s"},
	Short:   "Search HN stories or comments",
	Long: `Search HN stories or comments. The query is optional, so filters alone can
browse: hn search --tag show_hn --min-points 100 --sort date`,
	RunE: func(cmd *cobra.Command, args []string) error {
		return search.run(api.SearchOptions{
			Query:      strings.Join(args, " "),
			MinPoints:  searchMinPts,
			SortByDate: searchSort == "date",
		})
	},
}

var overCmd = &cobra.Command{
	Use:     "over POINTS",
	Aliases: []string{"o"},
	Short:   "List stories by minimum score, newest first",
	Long: `List stories with POINTS or more,
newest first. Search the last 24 hours
unless you set --after or --before.`,
	Example: "  hn over 200 -n 10\n  hn o 500 --after 2026-03-01",
	Args:    cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		points, err := strconv.Atoi(args[0])
		if err != nil || points <= 0 {
			return errPoints
		}
		opts := api.SearchOptions{MinPoints: points, SortByDate: true}
		if over.after == "" && over.before == "" {
			since := time.Now().Add(-24 * time.Hour)
			opts.AfterTime = &since
		}
		return over.run(opts)
	},
}

func (f *searchFilters) run(opts api.SearchOptions) error {
	tags := []string{"story"}
	if f.comments {
		tags = []string{"comment"}
	}
	if f.tag != "" {
		tags = append(tags, f.tag)
	}
	if f.by != "" {
		tags = append(tags, "author_"+f.by)
	}

	var err error
	if opts.AfterTime == nil {
		opts.AfterTime, err = parseDate(f.after)
		if err != nil {
			return err
		}
	}
	opts.BeforeTime, err = parseDate(f.before)
	if err != nil {
		return err
	}

	opts.Tags = strings.Join(tags, ",")
	opts.NumResults = f.num
	opts.Page = f.page
	opts.URLOnly = f.urlOnly
	result, err := client().Search(opts)
	if err != nil {
		return err
	}

	if len(result.Hits) == 0 {
		return ErrNoResults{}
	}

	if jsonOutput {
		return output.JSON(result)
	}
	output.FormatSearchResults(os.Stdout, result, f.comments)
	return nil
}

func init() {
	search.bind(searchCmd)
	over.bind(overCmd)
	searchCmd.Flags().BoolVar(&search.comments, "comments", false, "Search comments instead of stories")
	searchCmd.Flags().StringVar(&searchSort, "sort", "relevance", "Sort order: relevance or date")
	searchCmd.Flags().BoolVar(&search.urlOnly, "url", false, "Match the query against story URLs only")
	searchCmd.Flags().IntVar(&searchMinPts, "min-points", 0, "Minimum points filter")

	// Cobra parses negative numbers as shorthand flags before RunE.
	overCmd.SetFlagErrorFunc(func(cmd *cobra.Command, err error) error {
		var flagErr interface{ GetSpecifiedShortnames() string }
		if errors.As(err, &flagErr) {
			_, parseErr := strconv.ParseFloat(flagErr.GetSpecifiedShortnames(), 64)
			if parseErr == nil || errors.Is(parseErr, strconv.ErrRange) {
				return errPoints
			}
		}
		return err
	})
}

// --- front ---

var (
	frontNum  int
	frontFeed string
)

var frontCmd = &cobra.Command{
	Use:     "front",
	Aliases: []string{"f"},
	Short:   "Stories in site rank order",
	RunE: func(cmd *cobra.Command, args []string) error {
		result, err := client().Feed(frontFeed, frontNum)
		if err != nil {
			return err
		}

		if len(result.Hits) == 0 {
			return ErrNoResults{}
		}

		if jsonOutput {
			return output.JSON(result)
		}
		output.FormatFeed(os.Stdout, result, frontFeed)
		return nil
	},
}

func init() {
	frontCmd.Flags().IntVarP(&frontNum, "num", "n", 30, "Number of stories")
	frontCmd.Flags().StringVar(&frontFeed, "feed", "top", "Feed: "+strings.Join(api.FeedNames(), ", "))
}

// --- read ---

var (
	readNum      int
	readReplies  int
	readDepth    int
	readMaxChars int
	readExpand   bool
)

var readCmd = &cobra.Command{
	Use:     "read ID",
	Aliases: []string{"r"},
	Short:   "Read a story or comment with its top comments",
	Long: `Read a story or comment with its comments in site rank order. The output is
capped to fit an agent's context, and names what it leaves out. Comment IDs
open a collapsed thread: hn read COMMENT_ID.

--json returns the whole tree and ignores the caps. Only top-level comments
and the direct replies of the first -n comments are in rank order.`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		item, err := client().GetItem(args[0])
		if err != nil {
			return err
		}

		opts := output.ReadOptions{Num: readNum, Replies: readReplies, Depth: readDepth, MaxChars: readMaxChars}
		if readExpand {
			opts = output.ReadOptions{Replies: -1, Depth: -1}
		}

		if err := client().RankComments(item, opts.Num); err != nil {
			fmt.Fprintf(os.Stderr, "warning: comments are oldest first: %v\n", err)
		}

		if jsonOutput {
			return output.JSON(item)
		}
		output.FormatItem(os.Stdout, item, opts)
		return nil
	},
}

func init() {
	readCmd.Flags().IntVarP(&readNum, "num", "n", 20, "Top comments to show, 0 for all")
	readCmd.Flags().IntVar(&readReplies, "replies", 3, "Replies to show per comment")
	readCmd.Flags().IntVar(&readDepth, "depth", 1, "Levels of replies to show")
	readCmd.Flags().IntVar(&readMaxChars, "max-chars", 800, "Characters per comment, 0 for no cap")
	readCmd.Flags().BoolVar(&readExpand, "expand", false, "Show every comment in full")
}

// --- user ---

var userCmd = &cobra.Command{
	Use:     "user USERNAME",
	Aliases: []string{"u"},
	Short:   "User profile and stats",
	Args:    cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		user, err := client().GetUser(args[0])
		if err != nil {
			return err
		}

		if jsonOutput {
			return output.JSON(user)
		}
		output.FormatUser(os.Stdout, user)
		return nil
	},
}

// --- status ---

var statusCmd = &cobra.Command{
	Use:   "status",
	Short: "API health check",
	RunE: func(cmd *cobra.Command, args []string) error {
		latency, err := client().HealthCheck()
		if err != nil {
			if jsonOutput {
				if jsonErr := output.JSON(map[string]any{"status": "error", "error": err.Error()}); jsonErr != nil {
					return jsonErr
				}
			}
			return fmt.Errorf("HN API: DOWN (%w)", err)
		}

		if jsonOutput {
			return output.JSON(map[string]any{
				"status":     "ok",
				"latency_ms": latency.Milliseconds(),
				"api_url":    api.BaseURL,
			})
		}
		fmt.Fprintf(os.Stdout, "HN API: OK (%dms)\n", latency.Milliseconds())
		return nil
	},
}

// --- version ---

var versionCmd = &cobra.Command{
	Use:   "version",
	Short: "Print version info",
	Run: func(cmd *cobra.Command, args []string) {
		if jsonOutput {
			_ = output.JSON(map[string]string{
				"version": appVersion,
				"commit":  appCommit,
				"date":    appDate,
			})
			return
		}
		fmt.Printf("hn %s", appVersion)
		if appCommit != "" {
			fmt.Printf(" (%s)", appCommit)
		}
		if appDate != "" {
			fmt.Printf(" built %s", appDate)
		}
		fmt.Println()
	},
}
